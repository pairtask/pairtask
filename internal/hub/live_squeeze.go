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
	// squeezeTime is how long this side then keeps no more links than were
	// left, so the one it closed doesn't come back and take the place again.
	squeezeTime = 10 * time.Minute
	// squeezeRetry leaves the closed link time to be gone at the relay.
	squeezeRetry = 500 * time.Millisecond
)

// squeeze is a bound on the links below liveLinks, for a while.
type squeeze struct {
	links int
	until time.Time
}

// most is how many links this side keeps now; the caller holds w.mu.
func (w *liveWiring) most(now time.Time) int {
	if now.Before(w.squeezed.until) {
		return w.squeezed.links
	}
	return liveLinks
}

// makePlace closes a quiet link when err, from a connection with contact,
// shows that the relay takes fewer than usual, and a message waits for
// contact. It reports whether one closes; contact is then called again.
func (h *Hub) makePlace(ctx context.Context, contact string, err error) bool {
	if relayRefusal(err) != protocol.RelayWorkspaceFull || !h.outbox(contact, 0).messagesWaiting(ctx) {
		return false
	}
	l := h.retireQuiet(h.places.fewWith(contact))
	if l == nil {
		return false
	}
	h.log.Info("a quiet link closes: the relay takes fewer connections than usual", "contact", protocol.ShortKey(l.contact))
	h.authority.after(squeezeRetry, func() {
		if ctx.Err() != nil {
			return
		}
		h.door(contact).knockAnew()
		h.SyncMessages(contact)
	})
	return true
}

// retireQuiet closes the link with one of contacts that has been quiet the
// longest, nil when none has for squeezeQuiet.
func (h *Hub) retireQuiet(contacts map[string]bool) *liveLink {
	w, now := &h.live, h.contactNow()
	w.mu.Lock()
	defer w.mu.Unlock()
	l := w.quietest(now.Add(-squeezeQuiet), func(contact string) bool { return contacts[contact] })
	if l == nil {
		return nil
	}
	w.retire(l)
	w.squeezed = squeeze{w.open, now.Add(squeezeTime)}
	return l
}

// fewWith are the contacts with a connection at the relay that contact was
// last called through, empty when this side knows of too many there to blame
// a small limit.
func (p *relayPlaces) fewWith(contact string) map[string]bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	found := map[string]bool{}
	u := p.relays[p.lastRelay[contact]]
	if u == nil || u.open > squeezeBelow {
		return found
	}
	for c := range u.with {
		found[c] = true
	}
	return found
}
