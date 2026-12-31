package hub

import (
	"context"
	"math/rand/v2"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
)

// A workspace that fills its relay slots during a burst may have room
// again a second later (#816). Only a requested round or a knock can
// spend this allowance. Keep the usual poll and its backoff as a fallback.
const (
	capacityPerContact   = 2
	capacityPerWorkspace = 8
)

// clearsSoon reports a limit at one machine. Retrying when the relay or
// the whole space is full would send every machine back at once.
func clearsSoon(refusal string) bool {
	return refusal == protocol.RelayWorkspaceFull || refusal == protocol.RelayMachineBusy
}

// capacityRetries is one contact's allowance, under messageWiring.mu.
// The workspace counts all its contacts' retries under the same lock.
type capacityRetries struct {
	window  minuteCount
	pending *capacityWake
}

// capacityWake is a retry that waits. A later round invalidates it, even if
// the contact hasn't changed.
type capacityWake struct {
	pairing contactPairing
	knock   bool
}

// contactPairing tells whether a contact is still paired as it was, and
// reached where it was.
type contactPairing struct {
	generation         int64
	destination        string
	established, moved time.Time // in UTC, so equal times are ==
}

func pairingOf(c peer.Contact) contactPairing {
	return contactPairing{c.Generation, c.Destination, c.EstablishedAt.UTC(), c.DestinationAt.UTC()}
}

// retryCapacity tries c once more soon, within the allowance.
func (d door) retryCapacity(ctx context.Context, c peer.Contact, knock bool) {
	if ctx.Err() != nil {
		return
	}
	wake := &capacityWake{pairing: pairingOf(c), knock: knock}
	attempt := d.takeRetry(wake)
	if attempt == 0 {
		return
	}

	// Spread the two retries over 1–2 and 4–8 seconds. Hold neither the
	// contact nor a place in the worker pool while waiting.
	wait := time.Second + time.Duration(rand.Int64N(int64(time.Second)))
	if attempt > 1 {
		wait *= 4
	}
	d.h.authority.after(wait, func() {
		if ctx.Err() != nil || !d.h.pair.workers.Go(func() { d.capacityReady(ctx, wake) }) {
			d.finishCapacity(wake, false)
		}
	})
}

// takeRetry makes wake the contact's pending retry and says which of the
// minute's it is: 0 while another is pending, or with no allowance left.
func (d door) takeRetry(wake *capacityWake) (attempt int) {
	now := d.h.contactNow()
	d.do(func(s *doorState) {
		if s.capacity.pending != nil {
			return
		}
		here, all := &s.capacity.window, &d.h.msgs.capacityWindow
		*here, *all = here.at(now), all.at(now)
		if here.n >= capacityPerContact || all.n >= capacityPerWorkspace {
			return
		}
		here.n++
		all.n++
		s.capacity.pending = wake
		attempt = here.n
	})
	return attempt
}

// capacityReady asks for a round once wake's time has come, if it still
// makes sense.
func (d door) capacityReady(ctx context.Context, wake *capacityWake) {
	if d.finishCapacity(wake, d.stillPaired(ctx, wake.pairing)) && ctx.Err() == nil {
		d.h.SyncMessages(d.contact)
	}
}

// finishCapacity ends wake, unless a round did already, and reports whether
// it leads to another try.
func (d door) finishCapacity(wake *capacityWake, valid bool) (resume bool) {
	d.do(func(s *doorState) {
		if s.capacity.pending != wake {
			return
		}
		s.capacity.pending = nil
		if valid && wake.knock {
			// Leave the stop on ten empty sessions intact. mayKnock checks
			// the queue, the contact and the link again after the wait.
			s.next = time.Time{}
		}
		resume = valid
	})
	return resume
}

// stillPaired: the contact is as it was, not paused, and has no live link.
func (d door) stillPaired(ctx context.Context, was contactPairing) bool {
	if !d.h.canDial() || d.h.Live(d.contact) {
		return false
	}
	c, found := d.h.storedContact(ctx, d.contact)
	return found && c.PausedAt.IsZero() && pairingOf(c) == was
}

// pollEarlier moves the next ordinary poll into the next minute when
// something waits for the contact and the quick retries are spent (#824).
// After a post to a large room the machine that sent it has used up its
// attempts of the minute, and has room for the receipts in the next one. No
// new timer: the poll looks at pauses, pairing and links as always.
func (d door) pollEarlier(ctx context.Context, failure syncOutcome) {
	if failure.relay != protocol.RelayMachineBusy || !d.h.outbox(d.contact, 0).waiting(ctx) {
		return
	}
	d.do(func(state *doorState) {
		now, s := d.h.contactNow(), d.h.msgs.syncs[d.contact]
		if s == nil || s.gen != failure.token.gen {
			return
		}
		if state.capacity.window.at(now).n == capacityPerContact {
			s.pollEarlier(now)
		}
	})
}

// pollEarlier is for the failure right after the two retries only, and
// leaves the count of failures: another one backs off as usual. The polls
// of many machines are spread over one tick. The caller holds
// messageWiring.mu.
func (s *MessageSync) pollEarlier(now time.Time) {
	if s.RelayRefusal != protocol.RelayMachineBusy {
		return // a newer session failed for another reason, and its pause counts
	}
	if s.Failures != capacityPerContact+1 || now.Sub(s.FailingSince) >= messageBackoffMin {
		return
	}
	early := now.Add(messageBackoffMin + time.Duration(rand.Int64N(int64(MessageActiveInterval))))
	if early.Before(s.NextAt) {
		s.NextAt = early
	}
}
