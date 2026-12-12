package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// WaitingNow counts what this side sent a contact that hasn't left, since
// the oldest; a delivered message no longer waits (#437).
func TestWaitingNowCountsUndeliveredMessages(t *testing.T) {
	f := newOperatorContactFixture(t)
	ctx := context.Background()
	for i, id := range []string{"first", "second", "third"} {
		_, err := f.db.PeerMessages().Queue(ctx, messaging.Outgoing{Contact: f.contact, ID: id, Text: "waiting", Now: messageAt.Add(time.Duration(i) * time.Minute)})
		pairOK(t, err)
	}
	waiting, err := f.db.PeerMessages().WaitingNow(ctx)
	pairOK(t, err)
	pairEqual(t, waiting[f.contact].Queued, 3)
	pairEqual(t, waiting[f.contact].Since.Equal(messageAt), true)
	one, found, err := f.db.PeerMessages().WaitingFor(ctx, f.contact)
	pairOK(t, err)
	pairEqual(t, found && one == waiting[f.contact], true)

	pairOK(t, f.db.PeerMessages().Delivered(ctx, f.contact, "first", messageAt.Add(time.Hour)))
	waiting, err = f.db.PeerMessages().WaitingNow(ctx)
	pairOK(t, err)
	pairEqual(t, waiting[f.contact].Queued, 2)
	pairEqual(t, waiting[f.contact].Since.Equal(messageAt.Add(time.Minute)), true)

	for _, id := range []string{"second", "third"} {
		pairOK(t, f.db.PeerMessages().Delivered(ctx, f.contact, id, messageAt.Add(time.Hour)))
	}
	waiting, err = f.db.PeerMessages().WaitingNow(ctx)
	pairOK(t, err)
	if _, found := waiting[f.contact]; found {
		t.Fatalf("delivered messages still wait: %+v", waiting)
	}
	if _, found, err := f.db.PeerMessages().WaitingFor(ctx, f.contact); err != nil || found {
		t.Fatalf("one contact's delivered messages still wait: %v %v", found, err)
	}
}
