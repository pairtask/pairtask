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

// knocksPerMinute bounds the knocks at one contact. The side knocked at
// takes a few more, so the two never disagree on the last one.
const (
	knocksPerMinute  = 10
	emptiesPerMinute = knocksPerMinute + 2
)

// knockYields is how long a round or a notice waits for a knock to release
// the contact.
const knockYields = 3 * time.Second

// doorState is what a contact's door remembers, under messageWiring.mu.
type doorState struct {
	owed     bool       // a round, or a knock, follows the session that runs
	failures int        // knocks since the last round
	next     time.Time  // no knock before
	running  *knockCall // the knock under way
	empties  minuteCount
	// Retry allowance after a relay refusal (#816).
	capacity capacityRetries
}

// knockCall is a knock under way.
type knockCall struct {
	cancel context.CancelFunc
	over   chan struct{} // closed once it has released the contact
}

// minuteCount counts events in the minute that began with the first.
type minuteCount struct {
	since time.Time
	n     int
}

// at is the count as of now: a minute that is over counts no more.
func (e minuteCount) at(now time.Time) minuteCount {
	if now.Sub(e.since) >= messageBackoffMin {
		return minuteCount{since: now}
	}
	return e
}

// door is where rounds, knocks and notices of one contact meet.
type door struct {
	h       *Hub
	contact string
}

func (h *Hub) door(contact string) door {
	h.msgs.init()
	return door{h, contact}
}

// do runs f on the door's state.
func (d door) do(f func(s *doorState)) {
	w := &d.h.msgs
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.doors[d.contact]
	if s == nil {
		s = &doorState{}
		w.doors[d.contact] = s
	}
	f(s)
}

// knock asks the side that dials the contact for a round, when something
// waits for it here and no live link would carry it.
func (d door) knock(ctx context.Context) {
	if !d.mayKnock(ctx) {
		return
	}
	call, dialCtx := d.startKnock(ctx)
	if call == nil {
		return // one is under way: the round it brings takes everything along
	}
	defer d.endKnock(call)
	end, free := d.claimOrOwe()
	if !free {
		return // the session that runs may take it along; else its end asks again
	}
	defer end(false)
	if !d.mayKnock(dialCtx) {
		return // since it was asked, another knock or a link may have taken it along
	}
	d.countKnock()
	if c, err := d.dialKnock(dialCtx); dialCtx.Err() == nil && triesSoon(err) && !d.h.makePlace(ctx, d.contact, err) {
		d.retryCapacity(ctx, c, true)
	}
}

// dialKnock opens the session that is the knock.
func (d door) dialKnock(ctx context.Context) (peer.Contact, error) {
	c, routes, err := d.h.noticeRoute(ctx, d.contact)
	if err != nil || len(routes) == 0 {
		return c, err
	}
	settle := d.h.holdCallback(d.contact, routes)
	err = d.h.controlDial(ctx, c, routes, 0)
	settle(err == nil)
	return c, err
}

// mayKnock: this side may reach the contact, isn't the one that dials it,
// and has something for it that no live link takes.
func (d door) mayKnock(ctx context.Context) bool {
	if !d.h.canDial() || d.h.Live(d.contact) {
		return false
	}
	if !d.knockDue() {
		return false
	}
	c, found, err := d.h.store.Contact(ctx, d.contact)
	if err != nil || !found {
		return false
	}
	return d.h.answersOnly(c) && d.h.outbox(d.contact, 0).waiting(ctx)
}

// answersOnly: c is confirmed, and this side never dials it for messages.
func (h *Hub) answersOnly(c peer.Contact) bool {
	return !dials(c, h.identity.Fingerprint()) && h.messagePins(c.IdentityKey)
}

func (d door) knockDue() (due bool) {
	now := d.h.pair.cfg.Clock()
	d.do(func(s *doorState) { due = !now.Before(s.next) && s.empties.at(now).n < knocksPerMinute })
	return due
}

// startKnock notes the knock before it claims the contact, so a round that
// finds the contact claimed by it also finds the knock. It is nil while
// another one is under way.
func (d door) startKnock(ctx context.Context) (call *knockCall, _ context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	d.do(func(s *doorState) {
		if s.running == nil {
			call = &knockCall{cancel: cancel, over: make(chan struct{})}
			s.running = call
		}
	})
	if call == nil {
		cancel()
	}
	return call, ctx
}

func (d door) endKnock(call *knockCall) {
	d.do(func(s *doorState) { s.running = nil })
	call.cancel()
	close(call.over)
}

// knockOver drops the knock at the contact, if one is under way, and
// reports whether it has released the contact.
func (d door) knockOver() bool {
	var call *knockCall
	d.do(func(s *doorState) { call = s.running })
	if call == nil {
		return false
	}
	call.cancel()
	late := time.NewTimer(knockYields)
	defer late.Stop()
	select {
	case <-call.over:
		return true
	case <-late.C:
		return false
	}
}

// countKnock schedules the next knock should this one bring no round: after
// a minute, then backing off up to the interval of the dialer's own polls.
func (d door) countKnock() {
	d.do(func(s *doorState) {
		s.failures++
		s.next = d.h.pair.cfg.Clock().Add(min(backoff(s.failures), MessageIdleInterval))
	})
}

// knockAnew lets the next knock go without its wait: the last one had no
// place, and now there is one. The stop on ten empty sessions stays.
func (d door) knockAnew() { d.do(func(s *doorState) { s.next = time.Time{} }) }

// roundTaken: a round begins, for whoever asked or knocked. The next knock
// needs no wait.
func (d door) roundTaken() {
	d.h.asked.set(d.contact, false)
	d.do(func(s *doorState) { s.failures, s.next, s.capacity.pending = 0, time.Time{}, nil })
}

// answerMessages claims contact for a round it dialed, or one on a live
// link. A knock at it still under way gives way: this is the round it asks
// for. Were the round refused, each side would wait for the other's claim.
func (h *Hub) answerMessages(contact string) (end func(moved bool), ok bool) {
	end, ok = h.beginMessages(contact)
	if ok || !h.door(contact).knockOver() {
		return end, ok
	}
	return h.beginMessages(contact)
}

// beginRound claims the contact for a round this side dials: a busy one
// gets it when the session that runs has ended.
func (d door) beginRound() (end func(moved bool), ok bool) {
	end, ok = d.claimOrOwe()
	if ok {
		d.roundTaken()
	}
	return end, ok
}

// claimOrOwe claims the contact for a session. One that is busy is owed a
// look at what waits for it, once the session that runs has ended.
func (d door) claimOrOwe() (end func(moved bool), ok bool) {
	d.oweRound(true) // before looking, so no end falls in between
	end, ok = d.h.claimContact(d.contact)
	if ok {
		d.oweRound(false)
	}
	return end, ok
}

// oweRound notes, or forgets, that the contact is owed a round when the
// session that claims it ends.
func (d door) oweRound(owed bool) { d.do(func(s *doorState) { s.owed = owed }) }

// roundOwed takes the round contact is owed. The caller holds w.mu.
func (w *messageWiring) roundOwed(contact string) bool {
	s := w.doors[contact]
	if s == nil || !s.owed {
		return false
	}
	s.owed = false
	return true
}

// returnControl gives back the place that a control session which carried
// nothing took in the contact's bound, so a notice after a knock isn't held
// up. That has its own bound: past it, empty sessions keep the place, and
// nobody knocks without end.
func (d door) returnControl() {
	d.do(func(s *doorState) {
		s.empties = s.empties.at(d.h.pair.cfg.Clock())
		s.empties.n++
		if s.empties.n <= emptiesPerMinute {
			delete(d.h.msgs.lastControl, d.contact)
		}
	})
}
