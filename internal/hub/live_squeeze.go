package hub

import (
	"context"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Whoever runs a relay may let a workspace hold fewer connections there
// than relayPlaceLimit. Live links and the listen slot can then take every
// place for good, and a message for anyone else would never leave (#821).
// So when the relay refuses such a call for want of a place although this
// side knows of few connections, one quiet link there closes.
const (
	// squeezeBelow: with more connections than this the refusal is no sign of
	// a small limit. The relay may only not have noticed the last closes yet.
	squeezeBelow = relayPlaceLimit - messageSyncs
	// squeezeQuiet is how long the link has to be quiet.
	squeezeQuiet = 3 * time.Second
	// squeezeTime is how long this side then keeps no more links there than
	// were left, so the closed one doesn't come back and take the place.
	squeezeTime = 10 * time.Minute
	// squeezeEvery: at most one link of a relay closes in that time.
	squeezeEvery = time.Minute
	// squeezeRetry leaves the closed link time to be gone at the relay.
	squeezeRetry = 500 * time.Millisecond
)

// squeeze bounds the links through one relay for a while.
type squeeze struct {
	links int
	since time.Time // zero for no bound
}

func (s squeeze) holds(now time.Time) bool {
	return !s.since.IsZero() && now.Sub(s.since) < squeezeTime
}

// makePlace closes a quiet link when err, from a connection with the
// contact, shows that the relay takes fewer than usual, and a message waits
// for it. It reports whether one closes; the contact is then called again.
func (d door) makePlace(ctx context.Context, err error) bool {
	if relayRefusal(err) != protocol.RelayWorkspaceFull || !d.h.outbox(d.contact, 0).messagesWaiting(ctx) {
		return false
	}
	l := d.retireQuiet()
	if l == nil {
		return false
	}
	d.h.log.Info("a quiet link closes: the relay takes fewer connections than usual", "contact", protocol.ShortKey(l.contact))
	d.h.authority.after(squeezeRetry, func() {
		if ctx.Err() != nil {
			return
		}
		d.knockAnew()
		d.h.SyncMessages(d.contact)
	})
	return true
}

// triesSoon: another call to the contact follows err within seconds. One whose
// refusal closes a quiet link here needs no such retry: makePlace calls
// again.
func (d door) triesSoon(ctx context.Context, err error) bool {
	return triesSoon(err) && !d.makePlace(ctx, err)
}

// retireQuiet closes the link that has been quiet the longest of those
// through the relay the contact is called at, nil when none has for
// squeezeQuiet, or the relay gives no reason to.
func (d door) retireQuiet() *liveLink {
	w, places, now := &d.h.live, &d.h.places, d.h.contactNow()
	w.mu.Lock()
	defer w.mu.Unlock()
	relay, ok := places.squeezable(d.contact, now)
	if !ok {
		return nil
	}
	l := w.quietest(now.Add(-squeezeQuiet), func(c string) bool { return places.through(relayLeg{relay, c}) })
	if l == nil {
		return nil
	}
	w.retire(l)
	places.squeeze(relay, squeeze{places.linksThrough(relay, w.links), now})
	return l
}

// linksFull: no further link opens, or none through the contact's relay. The
// caller holds live.mu, and makes the door itself: h.door takes msgs.mu, and
// whoever holds that may be asking for live links.
func (d door) linksFull() bool {
	return d.h.live.open >= liveLinks || d.squeezed()
}

// squeezed: the contact's relay was found to take few connections, and holds
// as many links as were left then. The caller holds w.mu.
func (d door) squeezed() bool {
	p := &d.h.places
	p.mu.Lock()
	relay := p.lastRelay[d.contact]
	u := p.relays[relay]
	if u == nil || !u.squeezed.holds(d.h.contactNow()) {
		p.mu.Unlock()
		return false
	}
	most := u.squeezed.links
	p.mu.Unlock()
	return p.linksThrough(relay, d.h.live.links) >= most
}

// squeezable is the relay contact was last called at, when its refusal is
// a sign of a small limit and no link there closed lately.
func (p *relayPlaces) squeezable(contact string, now time.Time) (relay string, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	relay = p.lastRelay[contact]
	u := p.relays[relay]
	if u == nil || u.open > squeezeBelow {
		return relay, false
	}
	return relay, u.squeezed.since.IsZero() || now.Sub(u.squeezed.since) >= squeezeEvery
}

func (p *relayPlaces) squeeze(relay string, s squeeze) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.at(relay).squeezed = s
}

// through: such a connection is open.
func (p *relayPlaces) through(l relayLeg) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.at(l.relay).with[l.contact] > 0
}

func (p *relayPlaces) linksThrough(relay string, links map[string]*liveLink) int {
	n := 0
	for contact := range links {
		if p.through(relayLeg{relay, contact}) {
			n++
		}
	}
	return n
}
