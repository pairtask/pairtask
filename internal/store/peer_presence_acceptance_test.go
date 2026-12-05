package store_test

import (
	"context"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// What a contact said it is belongs to that pairing (#497): after a
// re-pair the contact has said nothing yet, so an old reader can't
// reappear (case by codex-1).
func TestPeerPresenceStartsEmptyAfterARepair(t *testing.T) {
	f := namespaceFixture(t)
	ctx := context.Background()
	said := messaging.Presence{Kind: messaging.KindDesktop, Readers: []string{"Claude Desktop"}}
	changed, err := f.db.PeerMessages().SetPeerPresence(ctx, f.key, said, messageAt)
	pairOK(t, err)
	if !changed {
		t.Fatal("a first presence didn't count as a change")
	}
	got, err := f.db.PeerMessages().PeerPresence(ctx, f.key)
	pairOK(t, err)
	if got.Kind != messaging.KindDesktop || got.At.IsZero() {
		t.Fatalf("stored presence %+v", got)
	}
	if len(got.Readers) != 1 {
		t.Fatalf("stored readers %+v", got.Readers)
	}
	namespaceRepair(t, f)
	got, err = f.db.PeerMessages().PeerPresence(ctx, f.key)
	pairOK(t, err)
	if !got.At.IsZero() {
		t.Fatalf("presence from the last pairing after a re-pair: %+v", got)
	}
	if len(got.Readers) != 0 {
		t.Fatalf("readers from the last pairing: %+v", got.Readers)
	}
}
