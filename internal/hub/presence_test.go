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
	if p := h.ownPresence(); p.Kind != messaging.KindDesktop || !slices.Equal(p.Readers, []string{"Claude Desktop"}) {
		t.Fatalf("a Desktop says %+v", p)
	}
	readers = nil
	if p := h.ownPresence(); p.Kind != messaging.KindDesktop || len(p.Readers) != 0 {
		t.Fatalf("a Desktop with no reader attached says %+v", p)
	}
}

// A contact page carries what the contact last said, current only while
// fresh; nothing at all before the contact says (an older version).
func TestContactPresenceIsCurrentOnlyWhileFresh(t *testing.T) {
	h := newTestHub(t)
	ctx := context.Background()
	peer := h.store.PeerMessages()
	const contact = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	if p, err := h.contactPresence(ctx, peer, contact); err != nil || p != nil {
		t.Fatalf("before the contact said anything: %+v, %v", p, err)
	}
	now := h.pair.cfg.Clock()
	said := messaging.Presence{Kind: messaging.KindDesktop, Readers: []string{"Claude Desktop"}}
	if _, err := peer.SetPeerPresence(ctx, contact, said, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	p, err := h.contactPresence(ctx, peer, contact)
	if err != nil || p == nil || p.Kind != "desktop" || !slices.Equal(p.Readers, said.Readers) || !p.Current {
		t.Fatalf("a fresh report: %+v, %v", p, err)
	}
	if _, err := peer.SetPeerPresence(ctx, contact, said, now.Add(-protocol.ContactPresenceFresh-time.Second)); err != nil {
		t.Fatal(err)
	}
	if p, _ := h.contactPresence(ctx, peer, contact); p == nil || p.Current {
		t.Fatalf("an old report still current: %+v", p)
	}
}
