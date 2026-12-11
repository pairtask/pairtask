package desktop

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestCheckConnectionRefusalCannotBeReportedAsFreshRound(t *testing.T) {
	key := "sha256:" + strings.Repeat("a", 64)
	n := inboxDeliveryNode(t, func(req protocol.Message) protocol.Message {
		if req.Type == protocol.TypeOperatorPairing {
			return protocol.Message{Type: protocol.TypeOperatorPairingResult, PairingResult: &protocol.PairingSnapshot{Contacts: []protocol.PairingContactView{{IdentityKey: key, Name: "Peer", Confirmed: true}}}}
		}
		if req.ContactOp == protocol.ContactOpSync {
			return protocol.Message{Type: protocol.TypeError, Code: protocol.ErrContactRefused, Detail: "paused by you"}
		}
		// A previous in-flight session can finish around a local refusal. It
		// isn't evidence that this refused request actually checked the peer.
		now := time.Now()
		return protocol.Message{Type: protocol.TypeOperatorContactResult, ContactPage: &protocol.ContactMessagePage{Contact: key, Sync: protocol.ContactSyncView{Dials: true, LastSuccess: &now}}}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := n.checkConnection(ctx, CheckConnectionArgs{Contact: key})
	if err != nil {
		t.Fatal(err)
	}
	if out.Reached || !strings.Contains(out.Problem, "paused by you") {
		t.Fatalf("refused check was treated as success: %+v", out)
	}
}
