package hub

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// A first refusal for a full inbox moves no message, yet starts a hold
// (#511): the message session that made it still tells the operator
// session, through a pairing change whose snapshot carries the hold.
func TestAFirstRefusalInAnIdleSessionMarksThePairingChanged(t *testing.T) {
	h, key := remoteHubFixture(t)
	ctx := context.Background()
	at := time.Now().UTC()
	for i := 1; i <= messaging.UnreadMessages; i++ {
		_, err := h.store.PeerMessages().Accept(ctx, key, messaging.Message{ID: fmt.Sprintf("in-%d", i), N: uint64(i), Text: "x", CreatedAt: at}, at)
		messageWorkerOK(t, err)
	}
	end, ok := h.beginMessages(key)
	messageSyncEqual(t, ok, true)
	end(false) // a session with nothing new: no hold yet, none to tell
	h.pair.dirty.Store(false)
	end, _ = h.beginMessages(key)
	n := messaging.UnreadMessages + 1
	answer, err := h.store.PeerMessages().Accept(ctx, key, messaging.Message{ID: fmt.Sprintf("in-%d", n), N: uint64(n), Text: "x", CreatedAt: at}, at)
	messageWorkerOK(t, err)
	messageSyncEqual(t, answer.Reason, messaging.ReasonInboxFull)
	end(false) // the refusal moved nothing
	messageSyncEqual(t, h.pair.dirty.Load(), true)
	snapshot := protocol.PairingSnapshot{}
	messageWorkerOK(t, h.contactsSnapshot(ctx, &snapshot, nil))
	var held *protocol.HeldFromView
	for _, c := range snapshot.Contacts {
		if c.IdentityKey == key && c.Summary != nil {
			held = c.Summary.HeldFrom
		}
	}
	if held == nil {
		t.Fatal("the snapshot doesn't carry the hold")
	}
	messageSyncEqual(t, held.Refused, 1)
}
