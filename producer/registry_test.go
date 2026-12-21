package producer

import (
	"errors"
	"fmt"
	"log"
	"testing"
)

type failingMQ struct{}

var errSetup = errors.New("setup failed")

func (f *failingMQ) setup(string, *log.Logger) error       { return errSetup }
func (f *failingMQ) inputMsg(string, chan []byte, *uint64) {}

func TestNewProducerRegistry(t *testing.T) {
	cases := map[string]interface{}{
		"kafka":           (*KafkaSarama)(nil),
		"kafka.sarama":    (*KafkaSarama)(nil),
		"kafka.segmentio": (*KafkaSegmentio)(nil),
		"nsq":             (*NSQ)(nil),
		"nats":            (*NATS)(nil),
		"rawSocket":       (*RawSocket)(nil),
	}
	for name, want := range cases {
		p := NewProducer(name)
		if p.MQ == nil {
			t.Errorf("NewProducer(%q): MQ is nil", name)
			continue
		}
		if got, wantT := typeName(p.MQ), typeName(want); got != wantT {
			t.Errorf("NewProducer(%q): MQ type = %s, want %s", name, got, wantT)
		}
	}
}

// An unknown name yields a producer with no MQ; Run must report that rather than panic.
func TestNewProducerUnknownName(t *testing.T) {
	p := NewProducer("no-such-mq")
	if p.MQ != nil {
		t.Errorf("unknown MQ name: MQ = %T, want nil", p.MQ)
	}
}

func TestRunReturnsSetupError(t *testing.T) {
	p := Producer{MQ: new(failingMQ), Chan: make(chan []byte)}
	if err := p.Run(); !errors.Is(err, errSetup) {
		t.Errorf("Run() error = %v, want %v", err, errSetup)
	}
}

func TestShutdownClosesChannel(t *testing.T) {
	ch := make(chan []byte, 1)
	p := Producer{Chan: ch}
	p.Shutdown()
	if _, ok := <-ch; ok {
		t.Error("channel still open after Shutdown")
	}
}

func typeName(v interface{}) string {
	return fmt.Sprintf("%T", v)
}
