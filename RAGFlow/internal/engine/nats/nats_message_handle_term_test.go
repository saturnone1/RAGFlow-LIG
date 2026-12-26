package nats

import (
	"testing"

	"github.com/nats-io/nats.go/jetstream"
)

type deliveryMsg struct {
	subjectOnlyMsg
	meta  *jetstream.MsgMetadata
	termd int
}

func (m *deliveryMsg) Metadata() (*jetstream.MsgMetadata, error) { return m.meta, nil }
func (m *deliveryMsg) Term() error                                { m.termd++; return nil }

func TestNatsMessageHandleDeliveryCountAndTerm(t *testing.T) {
	msg := &deliveryMsg{meta: &jetstream.MsgMetadata{NumDelivered: 7}}
	handle := NewNatsMessageHandle(msg)
	if got := handle.DeliveryCount(); got != 7 {
		t.Fatalf("DeliveryCount() = %d, want 7", got)
	}
	if err := handle.Term(); err != nil || msg.termd != 1 {
		t.Fatalf("Term() err=%v termd=%d, want nil and 1", err, msg.termd)
	}
}

func TestNatsMessageHandleDeliveryCountWithoutMetadata(t *testing.T) {
	handle := NewNatsMessageHandle(&subjectOnlyMsg{})
	if got := handle.DeliveryCount(); got != 0 {
		t.Fatalf("DeliveryCount() = %d, want 0 when metadata is unavailable", got)
	}
}
