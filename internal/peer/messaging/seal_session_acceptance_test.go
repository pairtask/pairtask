package messaging_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// v9PeerStore presents the same real SQLite store without the v10 SealStore
// capability, as an older peer does during version negotiation.
type v9PeerStore interface {
	messaging.ConsentStore
	messaging.OutcomeStore
	messaging.EpochStore
	messaging.VersionRecorder
}

type legacySealPeer struct{ v9PeerStore }

func TestSealSessionAcceptanceNewAndV9BothDirections(t *testing.T) {
	for _, dial := range []bool{false, true} {
		t.Run(map[bool]string{false: "serve", true: "dial"}[dial], func(t *testing.T) {
			newSide, _ := sessionFixture(t)
			oldSide, _ := sessionFixture(t)
			post, _ := sealOperatorMessage(t, sealBaseInbound(), sealSigner{"sender-person", "sender-device", sessionContact})
			_, err := newSide.PeerMessages().Queue(t.Context(), messaging.Outgoing{Contact: sessionContact, ID: post.ID, Text: post.Text, Now: sessionAt, Seal: post.Seal})
			sessionOK(t, err)
			var left, right messaging.Store = newSide.PeerMessages(), legacySealPeer{oldSide.PeerMessages()}
			if !dial {
				left, right = right, left
			}
			sessionSuccess(t, sessionExchange(t, left, right, 0))
			sessionRows(t, oldSide.PeerMessages(), 0)
			row := legacyRow(t, newSide, 1, post.ID)
			if row.State != messaging.StateRefused || row.Refusal.Class != messaging.Terminal || row.Refusal.Reason != messaging.ReasonPeerTooOld {
				t.Fatalf("v9 delivery: state %s refusal %+v", row.State, row.Refusal)
			}
			if row.SealDowngraded || !bytes.Equal(row.Seal, post.Seal) {
				t.Fatal("refusal stripped or downgraded the operator seal")
			}
		})
	}
}

func TestSealSessionAcceptanceNewPeersCarrySealEndToEnd(t *testing.T) {
	left, _ := sessionFixture(t)
	right := sealInboundFixture(t)
	ctx := context.Background()
	base := sealBaseInbound()
	m, keyID := sealOperatorMessage(t, base, sealSigner{"session-person", "session-device", sessionContact})
	_, err := left.PeerMessages().Queue(ctx, messaging.Outgoing{
		Contact: sessionContact, ID: m.ID, Text: m.Text, Now: sessionAt, Seal: m.Seal,
	})
	if err != nil {
		t.Fatal(err)
	}
	sessionSuccess(t, sessionExchange(t, left.PeerMessages(), right.PeerMessages(), 0))
	rows := sessionRows(t, right.PeerMessages(), 1)
	if rows[0].Direction != messaging.DirIn {
		t.Fatalf("v10 recipient row has wrong direction: %+v", rows[0])
	}
	if !bytes.Equal(rows[0].Seal, m.Seal) {
		t.Fatalf("v10 session did not carry seal end to end: %+v", rows[0])
	}
	requirePendingPersonKey(t, right, keyID)
}

func TestSealSessionAcceptanceReceiverRefusesTamperedSignedTraffic(t *testing.T) {
	left, _ := sessionFixture(t)
	right := sealInboundFixture(t)
	ctx := context.Background()
	m, _ := sealOperatorMessage(t, sealBaseInbound(), sealSigner{"wire-person", "wire-device", sessionContact})
	_, err := left.PeerMessages().Queue(ctx, messaging.Outgoing{
		Contact: sessionContact, ID: m.ID, Text: "relay altered the signed text", Now: sessionAt, Seal: m.Seal,
	})
	if err != nil {
		t.Fatal(err)
	}
	sessionSuccess(t, sessionExchange(t, left.PeerMessages(), right.PeerMessages(), 0))
	leftRows := sessionRows(t, left.PeerMessages(), 1)
	if leftRows[0].State != messaging.StateRefused || leftRows[0].Refusal.Reason != messaging.ReasonInvalidSeal {
		t.Fatalf("sender did not learn receiver refused tampering: %+v", leftRows[0])
	}
	rightRows, _, err := right.PeerMessages().Page(ctx, sessionContact, 0, 10)
	if err != nil || len(rightRows) != 0 {
		t.Fatalf("recipient persisted tampered signed traffic: rows=%+v err=%v", rightRows, err)
	}
}
