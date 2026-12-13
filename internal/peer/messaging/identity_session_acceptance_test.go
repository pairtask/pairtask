package messaging_test

import (
	"context"
	"errors"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
	"testing"
)

// Enable the experimental capability on this session's store only.
type identityEnabled struct{ *store.PeerMessages }

func (identityEnabled) ExchangesIdentity() bool { return true }

// A default store speaks rooms (15), never identity (16), even with a
// peer that offers identity (#497 moved identity to 14, #557 to 15, #622
// to 16).
func TestIdentityExchangeDefaultsToRoomVersion(t *testing.T) {
	db, _ := sessionFixture(t)
	bound, err := db.PeerMessages().Admit(context.Background(), sessionContact)
	sessionOK(t, err)
	frames := &scriptFrames{input: [][]byte{epochSessionHello(t, 16), epochSessionID(t, bound.PairingID())}}
	_, version, _ := sessionSide(frames, bound).OpenServe(context.Background())
	if version != messaging.RoomVersion {
		t.Fatalf("default broker negotiated %d with a v16 peer", version)
	}
}

func TestIdentityPhaseRefusesEarlyMessage(t *testing.T) {
	ctx := context.Background()
	db, _ := sessionFixture(t)
	bound, err := db.PeerMessages().Admit(ctx, sessionContact)
	if err != nil {
		t.Fatal(err)
	}
	msg := messaging.Message{ID: "early", N: 1, CreatedAt: sessionAt, Text: "before identity end"}
	frames := &scriptFrames{input: [][]byte{epochSessionHello(t, 16), epochSessionID(t, bound.PairingID()), sessionMessage(t, msg)}}
	_, version, err := sessionSide(frames, identityEnabled{bound}).OpenServe(ctx)
	if version != messaging.IdentityVersion || !errors.Is(err, messaging.ErrProtocol) {
		t.Fatalf("negotiated %d, error %v", version, err)
	}
	rows, _, err := db.PeerMessages().Page(ctx, sessionContact, 0, 10)
	if err != nil || len(rows) != 0 {
		t.Fatalf("after protocol error: %d messages, error %v", len(rows), err)
	}
}
