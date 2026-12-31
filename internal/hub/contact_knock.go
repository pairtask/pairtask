package hub

import (
	"context"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
)

// Knocks (#797). One side dials a contact for messages, always the same. In
// a large space not every pair keeps a live link, and what the other side
// has to say would wait for the dialer's next poll. So that side knocks: a
// control session, which either side may dial, that carries nothing. The
// dialer reads it as a knock and syncs once the session has ended. An older
// one answers it and does nothing more.

// knockTry is how knocking at a contact goes since the last round with it.
type knockTry struct {
	failures int
	next     time.Time
}

// knockCall is a knock under way.
type knockCall struct {
	cancel context.CancelFunc
	over   chan struct{} // closed once it has released the contact
}

// knock asks the side that dials contact for a round, when something waits
// for it here and no live link would carry it.
func (h *Hub) knock(ctx context.Context, contact string) {
	if !h.mayKnock(ctx, contact) {
		return
	}
	call, ctx := h.startKnock(ctx, contact)
	if call == nil {
		return // one is under way: the round it brings takes everything along
	}
	defer h.endKnock(contact, call)
	end, free := h.claimOrOwe(contact)
	if !free {
		return // the session that runs may take it along; else its end asks again
	}
	defer end(false)
	if h.Live(contact) {
		return // a link opened meanwhile, and carries it
	}
	h.countKnock(contact)
	c, routes, err := h.noticeRoute(ctx, contact)
	if err != nil || len(routes) == 0 {
		return
	}
	h.controlDial(ctx, c, routes, 0)
}

// startKnock notes the knock before it claims the contact, so a round that
// finds the contact claimed by it also finds the knock. It is nil while
// another one is under way.
func (h *Hub) startKnock(ctx context.Context, contact string) (*knockCall, context.Context) {
	w := &h.msgs
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.knocking[contact] != nil {
		return nil, ctx
	}
	ctx, cancel := context.WithCancel(ctx)
	call := &knockCall{cancel: cancel, over: make(chan struct{})}
	w.knocking[contact] = call
	return call, ctx
}

func (h *Hub) endKnock(contact string, call *knockCall) {
	w := &h.msgs
	w.mu.Lock()
	delete(w.knocking, contact)
	w.mu.Unlock()
	call.cancel()
	close(call.over)
}

// knockYields is how long a round waits for a knock to release the contact.
const knockYields = 3 * time.Second

// answerMessages claims contact for a round it dialed, or one on a live
// link. A knock at it still under way gives way: this is the round it asks
// for. Were the round refused, each side would wait for the other's claim.
func (h *Hub) answerMessages(contact string) (end func(moved bool), ok bool) {
	end, ok = h.beginMessages(contact)
	if ok || !h.knockOver(contact) {
		return end, ok
	}
	return h.beginMessages(contact)
}

// knockOver drops the knock at contact, if one is under way, and reports
// whether it has released the contact.
func (h *Hub) knockOver(contact string) bool {
	w := &h.msgs
	w.mu.Lock()
	call := w.knocking[contact]
	if call != nil {
		call.cancel()
	}
	w.mu.Unlock()
	if call == nil {
		return false
	}
	late := time.NewTimer(knockYields)
	defer late.Stop()
	select {
	case <-call.over:
		return true
	case <-late.C:
		return false
	}
}

// mayKnock: this side may reach contact, isn't the one that dials it, and
// has something for it that no live link takes.
func (h *Hub) mayKnock(ctx context.Context, contact string) bool {
	if !h.canDial() || h.Live(contact) || !h.knockDue(contact) {
		return false
	}
	c, found, err := h.store.Contact(ctx, contact)
	if err != nil || !found {
		return false
	}
	return h.answersOnly(c) && (outbox{h.store.PeerMessages(), contact, h.pair.cfg.Clock()}).waiting(ctx)
}

// answersOnly: c is confirmed, and this side never dials it for messages.
func (h *Hub) answersOnly(c peer.Contact) bool {
	return !dials(c, h.identity.Fingerprint()) && h.messagePins(c.IdentityKey)
}

func (h *Hub) knockDue(contact string) bool {
	w := &h.msgs
	w.init()
	w.mu.Lock()
	defer w.mu.Unlock()
	now := h.pair.cfg.Clock()
	return !now.Before(w.knocks[contact].next) && w.empties[contact].at(now).n < knocksPerMinute
}

// countKnock schedules the next knock should this one bring no round: after
// a minute, then backing off up to the interval of the dialer's own polls.
func (h *Hub) countKnock(contact string) {
	w := &h.msgs
	w.mu.Lock()
	defer w.mu.Unlock()
	t := w.knocks[contact]
	t.failures++
	t.next = h.pair.cfg.Clock().Add(min(backoff(t.failures), MessageIdleInterval))
	w.knocks[contact] = t
}

// forgetKnocks: a round with contact begins, so the next knock needs no wait.
func (w *messageWiring) forgetKnocks(contact string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.knocks, contact)
}

// claimOrOwe claims contact for a session. One that is busy is owed a look
// at what waits for it, once the session that runs has ended.
func (h *Hub) claimOrOwe(contact string) (end func(moved bool), ok bool) {
	w := &h.msgs
	w.init()
	w.oweRound(contact, true) // before looking, so no end falls in between
	end, ok = h.claimContact(contact)
	if ok {
		w.oweRound(contact, false)
	}
	return end, ok
}

// oweRound notes, or forgets, that contact is owed a round when the session
// that claims it ends.
func (w *messageWiring) oweRound(contact string, owed bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if owed {
		w.owedRound[contact] = true
		return
	}
	delete(w.owedRound, contact)
}

// knocksPerMinute bounds the knocks at one contact. The side knocked at
// takes a few more, so the two never disagree on the last one.
const (
	knocksPerMinute  = 10
	emptiesPerMinute = knocksPerMinute + 2
)

// emptyCalls counts a contact's control sessions that carried nothing, in
// the minute that began with the first.
type emptyCalls struct {
	since time.Time
	n     int
}

// at is the count as of now: a minute that is over counts no more.
func (e emptyCalls) at(now time.Time) emptyCalls {
	if now.Sub(e.since) >= messageBackoffMin {
		return emptyCalls{since: now}
	}
	return e
}

// returnControl gives back the place that a control session which carried
// nothing took in the contact's bound, so a notice after a knock isn't held
// up. That has its own bound: past it, empty sessions keep the place, and
// nobody knocks without end.
func (h *Hub) returnControl(contact string) {
	w := &h.msgs
	w.mu.Lock()
	defer w.mu.Unlock()
	e := w.empties[contact].at(h.pair.cfg.Clock())
	e.n++
	w.empties[contact] = e
	if e.n <= emptiesPerMinute {
		delete(w.lastControl, contact)
	}
}
