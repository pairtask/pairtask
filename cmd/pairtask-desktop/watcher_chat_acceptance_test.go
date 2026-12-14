//go:build linux

package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/desktop"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Both the chat and the notifier must learn about the same contact change.
// Neither should consume the other one's update.
func TestChatBesideWatcher(t *testing.T) {
	p := newDesktopPair(t)
	p.redeem(t)
	if err := p.a.Close(); err != nil {
		t.Fatal(err)
	}
	p.a = nil
	notices := make(chan string, 8)
	on := true
	cfg := desktop.Config{Dir: p.dir, Name: "Desktop A", NotifyGiven: &on, Notify: func(ctx context.Context, title, body string) error {
		select {
		case notices <- title + " " + body:
		case <-ctx.Done():
		}
		return nil
	}}
	node, err := desktop.Start(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	p.a = node
	assertDesktopSockets(t, p.dir)
	tr, _, err := chat.SocketDialer(desktop.OperatorSocketPath(p.dir), 5*time.Second)(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	if _, err := tr.Request(protocol.Message{Type: protocol.TypeOperatorSnapshot}); err != nil {
		t.Fatal(err)
	}
	waitChatSnapshot(t, tr)
	const private = "never print this in a notification"
	p.b.call(t, protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpSend, ContactKey: p.identity, ContactText: private})
	waitChatNotice(t, tr, notices, p.bIdentity, private)
}

func waitChatSnapshot(t *testing.T, tr chat.Transport) {
	t.Helper()
	select {
	case m := <-tr.Incoming():
		if m.Snapshot == nil {
			t.Fatalf("no opening snapshot: %s", m.Type)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no opening snapshot")
	}
}

func waitChatNotice(t *testing.T, tr chat.Transport, notices <-chan string, contact, private string) {
	t.Helper()
	waitContactChange(t, tr, contact)
	select {
	case text := <-notices:
		if strings.Contains(text, private) {
			t.Fatal("notification disclosed message text")
		}
		if !strings.Contains(text, "unread") {
			t.Fatal("missing unread count")
		}
	case <-time.After(15 * time.Second):
		t.Fatal("no unread notification beside chat")
	}
}

func waitContactChange(t *testing.T, tr chat.Transport, contact string) {
	t.Helper()
	deadline := time.After(15 * time.Second)
	for {
		select {
		case m, ok := <-tr.Incoming():
			if !ok {
				t.Fatal("chat disconnected")
			}
			if m.Event == nil || m.Event.Kind != protocol.EventContactMessagesChanged {
				continue
			}
			if m.Event.ContactKey == contact {
				return
			}
		case <-deadline:
			t.Fatal("chat missed the contact change")
		}
	}
}
