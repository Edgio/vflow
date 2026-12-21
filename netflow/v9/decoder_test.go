//: ----------------------------------------------------------------------------
//: Copyright (C) 2017 Verizon.  All Rights Reserved.
//: All Rights Reserved
//:
//: file:    decoder_test.go
//: details: netflow v9 decoder tests and benchmarks
//: author:  Mehrdad Arshad Rad
//: date:    05/05/2017
//:
//: Licensed under the Apache License, Version 2.0 (the "License");
//: you may not use this file except in compliance with the License.
//: You may obtain a copy of the License at
//:
//:     http://www.apache.org/licenses/LICENSE-2.0
//:
//: Unless required by applicable law or agreed to in writing, software
//: distributed under the License is distributed on an "AS IS" BASIS,
//: WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//: See the License for the specific language governing permissions and
//: limitations under the License.
//: ----------------------------------------------------------------------------

package netflow9

import (
	"encoding/binary"
	"net"
	"strings"
	"testing"
)

// pktHeader builds a v9 packet header with the given version and record count.
func pktHeader(version, count uint16) []byte {
	b := make([]byte, 20)
	binary.BigEndian.PutUint16(b[0:], version)
	binary.BigEndian.PutUint16(b[2:], count)
	return b
}

// flowSet wraps body in a FlowSet header with the given id.
func flowSet(id uint16, body []byte) []byte {
	b := make([]byte, 4+len(body))
	binary.BigEndian.PutUint16(b[0:], id)
	binary.BigEndian.PutUint16(b[2:], uint16(len(b)))
	copy(b[4:], body)
	return b
}

// templateBody builds a template record: template id, then (element id, length) pairs.
func templateBody(tid uint16, fields ...uint16) []byte {
	b := make([]byte, 4+4*len(fields)/2)
	binary.BigEndian.PutUint16(b[0:], tid)
	binary.BigEndian.PutUint16(b[2:], uint16(len(fields)/2))
	for i := 0; i < len(fields); i += 2 {
		binary.BigEndian.PutUint16(b[4+2*i:], fields[i])
		binary.BigEndian.PutUint16(b[4+2*i+2:], fields[i+1])
	}
	return b
}

// Template 256: sourceIPv4 (8,4) destIPv4 (12,4) srcPort (7,2) dstPort (11,2) = 12 bytes per record.
var tpl256 = []uint16{8, 4, 12, 4, 7, 2, 11, 2}

func tpl256Record(src, dst net.IP, sport, dport uint16) []byte {
	b := make([]byte, 12)
	copy(b[0:4], src.To4())
	copy(b[4:8], dst.To4())
	binary.BigEndian.PutUint16(b[8:], sport)
	binary.BigEndian.PutUint16(b[10:], dport)
	return b
}

func decodeWith(t *testing.T, raddr net.IP, pkt []byte, mem MemCache) (*Message, error) {
	t.Helper()
	return NewDecoder(raddr, pkt).Decode(mem)
}

func fieldValue(t *testing.T, fields []DecodedField, id uint16) interface{} {
	t.Helper()
	for _, f := range fields {
		if f.ID == id {
			return f.Value
		}
	}
	t.Fatalf("field id %d not found in %+v", id, fields)
	return nil
}

func TestDecodeNoData(t *testing.T) {
	ip := net.ParseIP("127.0.0.1")
	mCache := GetCache("cache.file")
	body := []byte{}
	d := NewDecoder(ip, body)
	if _, err := d.Decode(mCache); err == nil {
		t.Error("expected err but nothing")
	}
}

func TestDecodeTemplateThenData(t *testing.T) {
	raddr := net.ParseIP("10.0.0.1")
	mem := GetCache("")

	var pkt []byte
	pkt = append(pkt, pktHeader(9, 3)...)
	pkt = append(pkt, flowSet(0, templateBody(256, tpl256...))...)
	pkt = append(pkt, flowSet(256,
		append(
			tpl256Record(net.ParseIP("192.0.2.1"), net.ParseIP("198.51.100.7"), 1234, 443),
			tpl256Record(net.ParseIP("192.0.2.2"), net.ParseIP("198.51.100.8"), 5555, 53)...,
		))...)

	msg, err := decodeWith(t, raddr, pkt, mem)
	if err != nil {
		t.Fatal("unexpected error", err)
	}

	if msg.AgentID != "10.0.0.1" {
		t.Errorf("AgentID = %q, want 10.0.0.1", msg.AgentID)
	}
	if msg.Header.Version != 9 || msg.Header.Count != 3 {
		t.Errorf("header = %+v, want version 9 count 3", msg.Header)
	}
	if len(msg.DataSets) != 2 {
		t.Fatalf("got %d data sets, want 2", len(msg.DataSets))
	}

	first := msg.DataSets[0]
	if got := fieldValue(t, first, 8).(net.IP); !got.Equal(net.ParseIP("192.0.2.1")) {
		t.Errorf("sourceIPv4 = %v, want 192.0.2.1", got)
	}
	if got := fieldValue(t, first, 12).(net.IP); !got.Equal(net.ParseIP("198.51.100.7")) {
		t.Errorf("destIPv4 = %v, want 198.51.100.7", got)
	}
	if got := fieldValue(t, first, 7).(uint16); got != 1234 {
		t.Errorf("srcPort = %d, want 1234", got)
	}
	if got := fieldValue(t, first, 11).(uint16); got != 443 {
		t.Errorf("dstPort = %d, want 443", got)
	}

	second := msg.DataSets[1]
	if got := fieldValue(t, second, 7).(uint16); got != 5555 {
		t.Errorf("second srcPort = %d, want 5555", got)
	}
}

func TestDecodeTemplatePersistsAcrossPackets(t *testing.T) {
	raddr := net.ParseIP("10.0.0.1")
	mem := GetCache("")

	// First packet only carries the template.
	var tplPkt []byte
	tplPkt = append(tplPkt, pktHeader(9, 1)...)
	tplPkt = append(tplPkt, flowSet(0, templateBody(256, tpl256...))...)
	if _, err := decodeWith(t, raddr, tplPkt, mem); err != nil {
		t.Fatal("template packet: unexpected error", err)
	}

	// Second packet only carries data, relying on the cached template.
	var dataPkt []byte
	dataPkt = append(dataPkt, pktHeader(9, 1)...)
	dataPkt = append(dataPkt, flowSet(256,
		tpl256Record(net.ParseIP("192.0.2.9"), net.ParseIP("198.51.100.9"), 80, 8080))...)

	msg, err := decodeWith(t, raddr, dataPkt, mem)
	if err != nil {
		t.Fatal("data packet: unexpected error", err)
	}
	if len(msg.DataSets) != 1 {
		t.Fatalf("got %d data sets, want 1", len(msg.DataSets))
	}
	if got := fieldValue(t, msg.DataSets[0], 11).(uint16); got != 8080 {
		t.Errorf("dstPort = %d, want 8080", got)
	}
}

func TestDecodeTemplateScopedToExporter(t *testing.T) {
	mem := GetCache("")

	var tplPkt []byte
	tplPkt = append(tplPkt, pktHeader(9, 1)...)
	tplPkt = append(tplPkt, flowSet(0, templateBody(256, tpl256...))...)
	if _, err := decodeWith(t, net.ParseIP("10.0.0.1"), tplPkt, mem); err != nil {
		t.Fatal("template packet: unexpected error", err)
	}

	// Same template id from a different exporter must not resolve.
	var dataPkt []byte
	dataPkt = append(dataPkt, pktHeader(9, 1)...)
	dataPkt = append(dataPkt, flowSet(256,
		tpl256Record(net.ParseIP("192.0.2.9"), net.ParseIP("198.51.100.9"), 80, 8080))...)

	msg, err := decodeWith(t, net.ParseIP("10.0.0.2"), dataPkt, mem)
	if err == nil || !strings.Contains(err.Error(), "unknown netflow template id# 256") {
		t.Fatalf("err = %v, want unknown template 256", err)
	}
	if len(msg.DataSets) != 0 {
		t.Errorf("got %d data sets from unknown template, want 0", len(msg.DataSets))
	}
}

func TestDecodeDataWithUnknownTemplate(t *testing.T) {
	var pkt []byte
	pkt = append(pkt, pktHeader(9, 1)...)
	pkt = append(pkt, flowSet(300,
		tpl256Record(net.ParseIP("192.0.2.1"), net.ParseIP("198.51.100.1"), 1, 2))...)

	msg, err := decodeWith(t, net.ParseIP("10.0.0.1"), pkt, GetCache(""))
	if err == nil || !strings.Contains(err.Error(), "unknown netflow template id# 300") {
		t.Fatalf("err = %v, want unknown template 300", err)
	}
	if msg == nil {
		t.Fatal("expected a message alongside the non-fatal error")
	}
	if len(msg.DataSets) != 0 {
		t.Errorf("got %d data sets, want 0", len(msg.DataSets))
	}
}

func TestDecodeUnknownElementIsNonFatal(t *testing.T) {
	// Element 9999 is not in the IPFIX information model.
	var pkt []byte
	pkt = append(pkt, pktHeader(9, 2)...)
	pkt = append(pkt, flowSet(0, templateBody(256, 9999, 4, 7, 2))...)
	pkt = append(pkt, flowSet(256, []byte{1, 2, 3, 4, 0x1f, 0x90, 0, 0})...)

	msg, err := decodeWith(t, net.ParseIP("10.0.0.1"), pkt, GetCache(""))
	if err == nil || !strings.Contains(err.Error(), "9999") {
		t.Fatalf("err = %v, want error naming element 9999", err)
	}
	if msg == nil {
		t.Fatal("expected a message alongside the non-fatal error")
	}
	if len(msg.DataSets) != 0 {
		t.Errorf("got %d data sets, want 0", len(msg.DataSets))
	}
}

func TestDecodeRejectsWrongVersion(t *testing.T) {
	pkt := pktHeader(5, 0)
	_, err := decodeWith(t, net.ParseIP("10.0.0.1"), pkt, GetCache(""))
	if err == nil || !strings.Contains(err.Error(), "invalid netflow version (5)") {
		t.Fatalf("err = %v, want invalid version 5", err)
	}
}

func TestDecodeTruncatedHeader(t *testing.T) {
	_, err := decodeWith(t, net.ParseIP("10.0.0.1"), pktHeader(9, 0)[:10], GetCache(""))
	if err == nil {
		t.Fatal("expected an error for a truncated header")
	}
}

func BenchmarkDecodeTemplateThenData(b *testing.B) {
	var pkt []byte
	pkt = append(pkt, pktHeader(9, 2)...)
	pkt = append(pkt, flowSet(0, templateBody(256, tpl256...))...)
	pkt = append(pkt, flowSet(256,
		append(
			tpl256Record(net.ParseIP("192.0.2.1"), net.ParseIP("198.51.100.7"), 1234, 443),
			tpl256Record(net.ParseIP("192.0.2.2"), net.ParseIP("198.51.100.8"), 5555, 53)...,
		))...)
	raddr := net.ParseIP("10.0.0.1")

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		mem := GetCache("")
		if _, err := NewDecoder(raddr, pkt).Decode(mem); err != nil {
			b.Fatal(err)
		}
	}
}
