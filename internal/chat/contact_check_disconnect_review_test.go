package chat

import (
	"testing"
	"time"
)

func TestPairCheckDisconnectInvalidatesTimerAndPendingCheck(t *testing.T) {
	m := &Model{}
	m.contacts.check = connectionCheck{gen: 7, contact: "peer", deadline: time.Now().Add(-time.Second)}
	m.status = "disconnected; reconnecting"
	m.contactsDisconnected()
	if cmd := m.onCheckTick(connectionCheckTick{gen: 7}); cmd != nil {
		t.Fatal("disconnected check scheduled more work")
	}
	if m.status != "disconnected; reconnecting" {
		t.Fatalf("old check timer hid disconnect: %q", m.status)
	}
	if m.contacts.check.contact != "" {
		t.Fatalf("disconnected check stayed active: %+v", m.contacts.check)
	}
}
