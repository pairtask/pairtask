package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

// A full inbox (#511): what counts toward its bound, and what each side
// can read of it. An acknowledgment counts as read for the bound; reading
// a page of messages never does.

// fillInbox receives the bound's worth of messages, in-1 onward.
func fillInbox(t *testing.T, s *store.PeerMessages, contact string) {
	t.Helper()
	for i := 1; i <= messaging.UnreadMessages; i++ {
		ackReceive(t, s, contact, messageWire(fmt.Sprintf("in-%d", i), uint64(i)))
	}
}

// held is the n-th message past the bound, as its sender offers it.
func held(n int) messaging.Message {
	return messageWire(fmt.Sprintf("held-%d", n), uint64(messaging.UnreadMessages+n))
}

// offered is how the inbox answers one more message.
func offered(t *testing.T, s *store.PeerMessages, contact string, m messaging.Message) messaging.Answer {
	t.Helper()
	answer, err := s.Accept(context.Background(), contact, m, messageAt)
	pairOK(t, err)
	return answer
}

func inboxWaiting(t *testing.T, s *store.PeerMessages, contact string) int {
	t.Helper()
	load, err := s.InboxLoad(context.Background(), contact)
	pairOK(t, err)
	pairEqual(t, load.Limit, messaging.UnreadMessages)
	return load.Waiting
}

func TestAnAcknowledgmentMakesRoomInAFullInboxAndMarksNothingRead(t *testing.T) {
	db, contact := messageFixture(t)
	s, ctx := db.PeerMessages(), context.Background()
	fillInbox(t, s, contact)
	pairEqual(t, inboxWaiting(t, s, contact), messaging.UnreadMessages)
	pairEqual(t, offered(t, s, contact, held(1)).Refusal, messaging.Refuse(messaging.ReasonInboxFull))

	// Reading the messages' page changes nothing: a poll alone never makes room.
	pairEqual(t, len(messagePage(t, s, contact)) > 0, true)
	pairEqual(t, offered(t, s, contact, held(1)).Refusal, messaging.Refuse(messaging.ReasonInboxFull))

	// One acknowledgment makes room for one, once: acknowledging it again adds none.
	for range 2 {
		_, _, err := s.Ack(ctx, contact, store.AckSelector{IDs: []string{"in-7"}}, messageAt)
		pairOK(t, err)
	}
	pairEqual(t, inboxWaiting(t, s, contact), messaging.UnreadMessages-1)
	pairEqual(t, offered(t, s, contact, held(1)).Stored, true)
	pairEqual(t, offered(t, s, contact, held(2)).Refusal, messaging.Refuse(messaging.ReasonInboxFull))

	// The acknowledged message is still unread, as every other one is.
	unread, err := s.UnreadCount(ctx, contact, true)
	pairOK(t, err)
	pairEqual(t, unread, messaging.UnreadMessages+1)
}

func TestMarkingReadMakesRoomAndTheHeldMessagesArriveInOrder(t *testing.T) {
	db, contact := messageFixture(t)
	s, ctx := db.PeerMessages(), context.Background()
	fillInbox(t, s, contact)
	pairEqual(t, offered(t, s, contact, held(1)).Refusal, messaging.Refuse(messaging.ReasonInboxFull))
	_, err := s.MarkRead(ctx, contact, []string{"in-1", "in-2"}, messageAt)
	pairOK(t, err)
	pairEqual(t, offered(t, s, contact, held(1)).Stored, true)
	pairEqual(t, offered(t, s, contact, held(2)).Stored, true)
	pairEqual(t, offered(t, s, contact, held(3)).Refusal, messaging.Refuse(messaging.ReasonInboxFull))
	cursor := map[string]int64{}
	for _, r := range messagePage(t, s, contact) {
		cursor[r.ID] = r.Cursor
	}
	pairEqual(t, cursor["in-256"] < cursor["held-1"] && cursor["held-1"] < cursor["held-2"], true) // in the order they were sent
	pairEqual(t, cursor["held-3"], int64(0))                                                       // still on the other side
}

func TestTheSenderReadsWhatAFullInboxHoldsOff(t *testing.T) {
	db, contact := messageFixture(t)
	s, ctx := db.PeerMessages(), context.Background()
	for i, at := range []time.Time{messageAt, messageAt.Add(time.Minute), messageAt.Add(2 * time.Minute)} {
		_, err := s.Queue(ctx, messaging.Outgoing{Contact: contact, ID: fmt.Sprintf("out-%d", i), Text: "text", Now: at})
		pairOK(t, err)
	}
	hold, err := s.InboxFullHold(ctx, contact)
	pairOK(t, err)
	pairEqual(t, hold.Queued, 0) // queued, and nothing has refused them

	full := messaging.Refuse(messaging.ReasonInboxFull)
	pairOK(t, s.Refused(ctx, contact, messaging.Refused{ID: "out-0", Refusal: full}))
	pairOK(t, s.Refused(ctx, contact, messaging.Refused{ID: "out-1", Refusal: full}))
	pairOK(t, s.Refused(ctx, contact, messaging.Refused{ID: "out-2", Refusal: messaging.Refuse(messaging.ReasonBusy)}))
	hold, err = s.InboxFullHold(ctx, contact)
	pairOK(t, err)
	pairEqual(t, hold.Queued, 2) // only a full inbox is this hold
	pairEqual(t, hold.Since.Equal(messageAt), true)

	// Delivered once their inbox has room: the hold shrinks to what still waits.
	pairOK(t, s.Delivered(ctx, contact, "out-0", messageAt.Add(time.Hour)))
	hold, err = s.InboxFullHold(ctx, contact)
	pairOK(t, err)
	pairEqual(t, hold.Queued, 1)
	pairEqual(t, hold.Since.Equal(messageAt.Add(time.Minute)), true)
}
