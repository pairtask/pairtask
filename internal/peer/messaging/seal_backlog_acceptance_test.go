package messaging_test

import (
	"bytes"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// A pre-upgrade outbox can contain unsigned operator messages. Reopening it
// under a broker with keys does not give the broker the operator's signature.
func TestSealBacklogAcceptanceRestartRefusesUnsigned(t *testing.T) {
	for _, old := range []bool{true, false} {
		t.Run(map[bool]string{true: "v9", false: "current"}[old], func(t *testing.T) {
			ctx := t.Context()
			before, path := sessionFixture(t)
			const id = "before-upgrade"
			_, err := before.PeerMessages().Queue(ctx, messaging.Outgoing{Contact: sessionContact, ID: id, Text: "queued before upgrade", Now: sessionAt})
			sessionOK(t, err)
			sessionOK(t, before.Close())
			after := sessionDB(t, path)
			peer := sealInboundFixture(t)
			sender, err := after.PeerMessages().Admit(ctx, sessionContact)
			sessionOK(t, err)
			receiver, err := peer.PeerMessages().Admit(ctx, sessionContact)
			sessionOK(t, err)
			var target messaging.Store = receiver
			if old {
				target = legacySealPeer{receiver}
			}
			post, _ := sealOperatorMessage(t, sealBaseInbound(), sealSigner{"sender-person", "sender-device", sessionContact})
			_, err = after.PeerMessages().Queue(ctx, messaging.Outgoing{Contact: sessionContact, ID: post.ID, Text: post.Text, Now: sessionAt, Seal: post.Seal})
			sessionOK(t, err)
			sessionSuccess(t, sessionExchange(t, sender, target, 0))
			requireUnsignedRefusal(t, legacyRow(t, after, 2, id))
			if old {
				legacyUserRows(t, peer, 0)
				return
			}
			got := legacyRow(t, peer, 1, post.ID)
			if got.Direction != messaging.DirIn || !bytes.Equal(got.Seal, post.Seal) {
				t.Fatal("the signed message behind the unsigned row did not arrive intact")
			}
		})
	}
}

func requireUnsignedRefusal(t *testing.T, row messaging.Row) {
	t.Helper()
	if row.State != messaging.StateRefused || row.Refusal.Class != messaging.Terminal {
		t.Fatalf("pre-upgrade row: state %s refusal %+v", row.State, row.Refusal)
	}
	if row.Refusal.Reason != messaging.ReasonUnsigned {
		t.Errorf("pre-upgrade refusal reason %q, want unsigned", row.Refusal.Reason)
	}
	if len(row.Seal) != 0 {
		t.Fatal("broker signed an old operator message")
	}
}
