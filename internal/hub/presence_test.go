package hub

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
)

// What this node tells contacts it is (#497): a broker by default; a
// Desktop once its owner hands the hub the readers, with only the
// connected ones.
func TestOwnPresenceIsABrokerUntilADesktopSetsReaders(t *testing.T) {
	h := newTestHub(t)
	if p := h.ownPresence(); p.Kind != messaging.KindBroker || len(p.Readers) != 0 {
		t.Fatalf("a hub without readers says %+v", p)
	}
	readers := []space.Reader{{Name: "Claude Desktop", State: "connected"}, {Name: "Old", State: "idle"}}
	h.SetDefaultReaders(func() []space.Reader { return readers })
	if p := h.ownPresence(); !slices.Equal(p.Readers, []string{"Claude Desktop"}) {
		t.Fatalf("a Desktop lists readers %+v", p.Readers)
	}
	if p := h.ownPresence(); p.Kind != messaging.KindDesktop {
		t.Fatalf("a Desktop says it is kind %d", p.Kind)
	}
	readers = nil
	if p := h.ownPresence(); p.Kind != messaging.KindDesktop || len(p.Readers) != 0 {
		t.Fatalf("a Desktop with no reader attached says %+v", p)
	}
}

// A contact page carries what the contact last said, current only while
// fresh; nothing at all before the contact says (an older version).
func TestContactPresenceIsCurrentOnlyWhileFresh(t *testing.T) {
	c := newPresenceContact(t)
	if p := c.page(t); p != nil {
		t.Fatalf("before the contact said anything: %+v", p)
	}
	c.say(t, time.Minute)
	p := c.page(t)
	if p == nil || !p.Current {
		t.Fatalf("a fresh report isn't current: %+v", p)
	}
	if p.Kind != "desktop" {
		t.Fatalf("a fresh report says kind %q", p.Kind)
	}
	if !slices.Equal(p.Readers, []string{"Claude Desktop"}) {
		t.Fatalf("a fresh report lists %+v", p.Readers)
	}
	c.say(t, protocol.ContactPresenceFresh+time.Second)
	if p := c.page(t); p == nil || p.Current {
		t.Fatalf("an old report still current: %+v", p)
	}
}

// presenceContact is one contact whose presence a hub test sets and reads.
type presenceContact struct {
	h   *Hub
	key string
}

func newPresenceContact(t *testing.T) presenceContact {
	t.Helper()
	return presenceContact{newTestHub(t), "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"}
}

// say records the contact saying it's a Desktop read by Claude Desktop, ago.
func (c presenceContact) say(t *testing.T, ago time.Duration) {
	t.Helper()
	said := messaging.Presence{Kind: messaging.KindDesktop, Readers: []string{"Claude Desktop"}}
	if _, err := c.h.store.PeerMessages().SetPeerPresence(context.Background(), c.key, said, c.h.pair.cfg.Clock().Add(-ago)); err != nil {
		t.Fatal(err)
	}
}

func (c presenceContact) page(t *testing.T) *protocol.ContactPresence {
	t.Helper()
	p, err := c.h.contactPresence(context.Background(), c.h.store.PeerMessages(), c.key)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
