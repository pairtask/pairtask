package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

// A hold on a contact's messages here (#511): it starts at the first
// refusal for a full inbox, keeps its start while refusals go on, and ends
// once the inbox has room; the next refusal starts a new one.

// offer is one message offered at a time.
type offer struct {
	m  messaging.Message
	at time.Time
}

func offeredAt(t *testing.T, s *store.PeerMessages, contact string, o offer) messaging.Answer {
	t.Helper()
	answer, err := s.Accept(context.Background(), contact, o.m, o.at)
	pairOK(t, err)
	return answer
}

func holdOn(t *testing.T, s *store.PeerMessages, contact string) (store.InboundHold, bool) {
	t.Helper()
	h, on, err := s.InboundHold(context.Background(), contact)
	pairOK(t, err)
	return h, on
}

func TestAHoldStartsAtTheFirstRefusalAndKeepsItsStart(t *testing.T) {
	db, contact := messageFixture(t)
	s := db.PeerMessages()
	fillInbox(t, s, contact)
	_, on := holdOn(t, s, contact)
	pairEqual(t, on, false) // full, but nothing refused yet
	first := messageAt.Add(time.Minute)
	pairEqual(t, offeredAt(t, s, contact, offer{held(1), first}).Refusal, messaging.Refuse(messaging.ReasonInboxFull))
	pairEqual(t, offeredAt(t, s, contact, offer{held(1), first.Add(time.Minute)}).Refusal, messaging.Refuse(messaging.ReasonInboxFull))
	h, on := holdOn(t, s, contact)
	pairEqual(t, on, true)
	pairEqual(t, h.Since.Equal(first), true)
	pairEqual(t, h.Refused, 2)
}

func TestReadingEndsAHoldAndTheNextRefusalStartsANewOne(t *testing.T) {
	db, contact := messageFixture(t)
	s, ctx := db.PeerMessages(), context.Background()
	fillInbox(t, s, contact)
	first := messageAt.Add(time.Minute)
	offeredAt(t, s, contact, offer{held(1), first})
	_, err := s.MarkRead(ctx, contact, []string{"in-1"}, messageAt)
	pairOK(t, err)
	_, on := holdOn(t, s, contact)
	pairEqual(t, on, false) // room again: the hold ended
	pairEqual(t, offeredAt(t, s, contact, offer{held(1), first}).Stored, true)
	later := first.Add(time.Hour)
	pairEqual(t, offeredAt(t, s, contact, offer{held(2), later}).Refusal, messaging.Refuse(messaging.ReasonInboxFull))
	h, on := holdOn(t, s, contact)
	pairEqual(t, on, true)
	pairEqual(t, h.Since.Equal(later), true)
	pairEqual(t, h.Refused, 1)
}

func TestAnAcknowledgmentEndsAHold(t *testing.T) {
	db, contact := messageFixture(t)
	s, ctx := db.PeerMessages(), context.Background()
	fillInbox(t, s, contact)
	offeredAt(t, s, contact, offer{held(1), messageAt.Add(time.Minute)})
	_, _, err := s.Ack(ctx, contact, store.AckSelector{IDs: []string{"in-7"}}, messageAt)
	pairOK(t, err)
	_, on := holdOn(t, s, contact)
	pairEqual(t, on, false)
}

// A review request over the shared review byte budget is refused as
// inbox_full too, but reading frees nothing of it: no hold, so nobody is
// told to mark read with nothing unread.
func TestAReviewBudgetRefusalStartsNoHold(t *testing.T) {
	f := consentAskByteFixture(t, true)
	a, err := f.consentAccept(t, 7, consentSizedAsk(t, 1), messageAt.Add(20*time.Minute))
	pairOK(t, err)
	pairEqual(t, a.Reason, messaging.ReasonInboxFull)
	_, on := holdOn(t, f.db.PeerMessages(), f.key)
	pairEqual(t, on, false)
}
