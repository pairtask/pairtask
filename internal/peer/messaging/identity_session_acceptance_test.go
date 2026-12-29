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

// A default store keeps claim states of room messages, but never negotiates the
// experimental identity phase. Room-only peers must still agree on v15.
func TestIdentityExchangeDefaultsToRoomClaimsVersion(t *testing.T) {
	for _, tc := range []struct{ offer, want byte }{
		{15, messaging.RoomVersion},
		{16, messaging.RoomJoinVersion},
		{17, messaging.RoomLeaveVersion},
		{18, messaging.RoomPersonVersion},
		{19, messaging.RoomMemberVersion},
		{20, messaging.EveryoneVersion},
		{21, messaging.OfferVersion},
		{22, messaging.CopySealVersion},
		{23, messaging.ReviewBindVersion},
		{24, messaging.RoomTagVersion},
		{25, messaging.RoomClaimsVersion},
		{26, messaging.RoomClaimsVersion},
	} {
		db, _ := sessionFixture(t)
		bound, err := db.PeerMessages().Admit(context.Background(), sessionContact)
		sessionOK(t, err)
		frames := &scriptFrames{input: [][]byte{epochSessionHello(t, tc.offer), epochSessionID(t, bound.PairingID())}}
		_, version, _ := sessionSide(frames, bound).OpenServe(context.Background())
		if version != tc.want {
			t.Fatalf("default broker negotiated %d with a v%d peer, want %d", version, tc.offer, tc.want)
		}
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
	frames := &scriptFrames{input: [][]byte{epochSessionHello(t, messaging.IdentityVersion), epochSessionID(t, bound.PairingID()), sessionMessage(t, msg)}}
	_, version, err := sessionSide(frames, identityEnabled{bound}).OpenServe(ctx)
	if version != messaging.IdentityVersion || !errors.Is(err, messaging.ErrProtocol) {
		t.Fatalf("negotiated %d, error %v", version, err)
	}
	rows, _, err := db.PeerMessages().Page(ctx, sessionContact, 0, 10)
	if err != nil || len(rows) != 0 {
		t.Fatalf("after protocol error: %d messages, error %v", len(rows), err)
	}
}
