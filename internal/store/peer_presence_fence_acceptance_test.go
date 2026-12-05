package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

// A session admitted before a re-pair can't write presence into the new
// pairing (case by codex-1).
func TestPresenceFromAnOldAdmissionStaysFenced(t *testing.T) {
	f := namespaceFixture(t)
	ctx := context.Background()
	old, err := f.db.PeerMessages().Admit(ctx, f.key)
	pairOK(t, err)
	first := messaging.Presence{Kind: messaging.KindDesktop, Readers: []string{"First reader"}}
	_, err = old.SetPeerPresence(ctx, f.key, first, messageAt)
	pairOK(t, err)
	namespaceRepair(t, f)
	_, err = old.SetPeerPresence(ctx, f.key, first, messageAt)
	if !errors.Is(err, store.ErrFenced) {
		t.Fatalf("old admission was not fenced: %v", err)
	}
	got, err := f.db.PeerMessages().PeerPresence(ctx, f.key)
	pairOK(t, err)
	if !got.At.IsZero() {
		t.Fatalf("old report returned in the current pairing: %+v", got)
	}
}
