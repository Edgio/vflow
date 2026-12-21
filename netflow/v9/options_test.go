package netflow9

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net"
	"strings"
	"testing"
)

// optionsTemplateBody builds an options template record (flowset id 1):
// template id, option scope length, option length, scope specs, option specs.
// scopeSpecs and optSpecs are flat (element id, length) pairs; lengths are in bytes.
func optionsTemplateBody(tid uint16, scopeSpecs, optSpecs []uint16, padding int) []byte {
	// Each field specifier is two uint16s (4 bytes); the header lengths are in bytes.
	scopeBytes := 2 * len(scopeSpecs)
	optBytes := 2 * len(optSpecs)
	b := make([]byte, 6+scopeBytes+optBytes+padding)
	binary.BigEndian.PutUint16(b[0:], tid)
	binary.BigEndian.PutUint16(b[2:], uint16(scopeBytes))
	binary.BigEndian.PutUint16(b[4:], uint16(optBytes))
	off := 6
	for _, v := range append(scopeSpecs, optSpecs...) {
		binary.BigEndian.PutUint16(b[off:], v)
		off += 2
	}
	return b
}

func TestDecodeOptionsTemplateThenData(t *testing.T) {
	raddr := net.ParseIP("10.0.0.1")
	mem := GetCache("")

	// Scope: sourceIPv4 (8, 4 bytes). Options: sourcePort (7, 2 bytes), destPort (11, 2 bytes).
	// Two padding bytes keep the flowset aligned to 4 bytes.
	var tpl []byte
	tpl = append(tpl, pktHeader(9, 1)...)
	tpl = append(tpl, flowSet(1, optionsTemplateBody(300,
		[]uint16{8, 4},
		[]uint16{7, 2, 11, 2},
		2,
	))...)
	if _, err := decodeWith(t, raddr, tpl, mem); err != nil {
		t.Fatal("options template: unexpected error", err)
	}

	var data []byte
	data = append(data, pktHeader(9, 1)...)
	data = append(data, flowSet(300, []byte{192, 0, 2, 5, 0x04, 0xd2, 0x01, 0xbb})...)

	msg, err := decodeWith(t, raddr, data, mem)
	if err != nil {
		t.Fatal("data: unexpected error", err)
	}
	if len(msg.DataSets) != 1 {
		t.Fatalf("got %d data sets, want 1", len(msg.DataSets))
	}

	ds := msg.DataSets[0]
	if got := fieldValue(t, ds, 8).(net.IP); !got.Equal(net.ParseIP("192.0.2.5")) {
		t.Errorf("scope sourceIPv4 = %v, want 192.0.2.5", got)
	}
	if got := fieldValue(t, ds, 7).(uint16); got != 1234 {
		t.Errorf("sourcePort = %d, want 1234", got)
	}
	if got := fieldValue(t, ds, 11).(uint16); got != 443 {
		t.Errorf("destPort = %d, want 443", got)
	}
}

func TestJSONMarshalIsValidJSON(t *testing.T) {
	var pkt []byte
	pkt = append(pkt, pktHeader(9, 2)...)
	pkt = append(pkt, flowSet(0, templateBody(256, tpl256...))...)
	pkt = append(pkt, flowSet(256,
		append(
			tpl256Record(net.ParseIP("192.0.2.1"), net.ParseIP("198.51.100.7"), 1234, 443),
			tpl256Record(net.ParseIP("192.0.2.2"), net.ParseIP("198.51.100.8"), 5555, 53)...,
		))...)

	msg, err := decodeWith(t, net.ParseIP("10.0.0.1"), pkt, GetCache(""))
	if err != nil {
		t.Fatal("unexpected error", err)
	}

	var buf bytes.Buffer
	if _, err := msg.JSONMarshal(&buf); err != nil {
		t.Fatal("JSONMarshal:", err)
	}

	var out struct {
		Agent    string `json:"AgentID"`
		DataSets [][]struct {
			I int `json:"I"`
			V any `json:"V"`
		} `json:"DataSets"`
	}
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, buf.String())
	}
	if len(out.DataSets) != 2 {
		t.Fatalf("got %d data sets in JSON, want 2", len(out.DataSets))
	}
	if n := len(out.DataSets[0]); n != 4 {
		t.Errorf("first data set has %d fields in JSON, want 4", n)
	}
}

func TestJSONMarshalEmptyMessage(t *testing.T) {
	msg := &Message{AgentID: "10.0.0.1"}
	var buf bytes.Buffer
	if _, err := msg.JSONMarshal(&buf); err != nil {
		t.Fatal("JSONMarshal:", err)
	}
	if !strings.Contains(buf.String(), `"DataSets":[]`) {
		t.Errorf("empty message JSON = %s, want an empty DataSets array", buf.String())
	}
}

func TestCombineErrors(t *testing.T) {
	if err := combineErrors(); err != nil {
		t.Errorf("no errors: got %v, want nil", err)
	}

	one := combineErrors(nonfatalError(errString("a")))
	if one == nil || one.Error() != "a" {
		t.Errorf("single error: got %v, want a", one)
	}

	multi := combineErrors(errString("a"), errString("b"))
	if multi == nil || !strings.Contains(multi.Error(), "- a") || !strings.Contains(multi.Error(), "- b") {
		t.Errorf("multiple errors: got %v, want both a and b listed", multi)
	}
}

type errString string

func (e errString) Error() string { return string(e) }
