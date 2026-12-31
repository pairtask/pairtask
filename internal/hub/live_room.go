package hub

import (
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// Making room (#797). A side that holds all its live links and talks with
// yet another contact closes the link that has been quiet the longest, so
// whoever talks stays connected. It does so only once both sides want to
// stay connected. A round without conversation makes no room, so a link
// closed this way isn't opened again at another's expense.

// linkQuiet is how long a link has to be quiet before it gives way.
const linkQuiet = time.Minute

// roundBegins notes that l runs a round, during which it never gives way.
func (h *Hub) roundBegins(l *liveLink) {
	w := &h.live
	w.mu.Lock()
	defer w.mu.Unlock()
	l.inRound = true
}

// roundEnds notes the end of l's round, and whether the two sides talked.
func (h *Hub) roundEnds(l *liveLink, talked bool) {
	w := &h.live
	w.mu.Lock()
	defer w.mu.Unlock()
	l.inRound = false
	if talked {
		l.talked = h.contactNow()
	}
}

// madeRoom: l was closed on purpose, for another contact's link.
func (h *Hub) madeRoom(l *liveLink) bool {
	h.live.mu.Lock()
	defer h.live.mu.Unlock()
	return l.gaveWay
}

// claimRoom is claimLive for a contact this side talks with: with all
// places taken, a quiet link gives way.
func (h *Hub) claimRoom(contact string, serving bool) (*liveLink, bool) {
	return h.awake(h.registerRoom(linkWish{contact, serving}))
}

// registerRoom closes the quiet link and takes its place in one step.
func (h *Hub) registerRoom(want linkWish) *liveLink {
	w := &h.live
	w.mu.Lock()
	defer w.mu.Unlock()
	if l := h.mayGiveWay(want.contact); l != nil {
		w.retire(l)
	}
	return h.register(want)
}

// retire closes l for another contact, and frees its place at once. The
// caller holds w.mu.
func (w *liveWiring) retire(l *liveLink) {
	l.gaveWay = true
	w.open--
	delete(w.links, l.contact)
	l.halt()
}

// mayGiveWay is the link that would make room for contact's, nil if none
// has to or none is quiet enough. While a replaced link still closes, more
// than all places are taken, and closing one frees none. The caller holds
// liveWiring.mu.
func (h *Hub) mayGiveWay(contact string) *liveLink {
	w := &h.live
	if h.paused.Load() {
		return nil
	}
	if w.open != w.most(h.contactNow()) || w.links[contact] != nil {
		return nil
	}
	return w.quietest(h.contactNow().Add(-linkQuiet), anyContact)
}

// idle: no round runs on l, and no offer counts on its place.
func (l *liveLink) idle() bool { return !l.inRound && !l.held }

func anyContact(string) bool { return true }

// quietest is the link, with a contact that among takes, that last talked
// the longest ago, and before since.
func (w *liveWiring) quietest(since time.Time, among func(contact string) bool) *liveLink {
	var found *liveLink
	for _, l := range w.links {
		if !among(l.contact) || !l.idle() {
			continue
		}
		if l.talked.Before(since) {
			found, since = l, l.talked
		}
	}
	return found
}

// linkOffer is the dialing side's offer to stay connected: with a link it
// has claimed, or with a quiet one held that gives way if the contact
// accepts. No two offers hold the same.
type linkOffer struct {
	h       *Hub
	contact string
	link    *liveLink
	quiet   *liveLink
}

// offerLink prepares the offer after a first round that did r.
func (h *Hub) offerLink(contact string, r messaging.Result) *linkOffer {
	o := &linkOffer{h: h, contact: contact}
	if l, ok := h.claimLive(contact, false); ok {
		o.link = l
		return o
	}
	if !r.Talked() {
		return o
	}
	h.live.mu.Lock()
	defer h.live.mu.Unlock()
	if o.quiet = h.mayGiveWay(contact); o.quiet != nil {
		o.quiet.held = true
	}
	return o
}

// stands: this side can stay connected.
func (o *linkOffer) stands() bool { return o.link != nil || o.quiet != nil }

// accepted is the link once the contact stays too, nil when the quiet one
// has begun to talk meanwhile and no other can give way.
func (o *linkOffer) accepted() *liveLink {
	if o.quiet != nil {
		o.letGo()
		o.link, _ = o.h.claimRoom(o.contact, false)
	}
	return o.link
}

// withdraw gives back what the offer took.
func (o *linkOffer) withdraw() {
	if o.link != nil {
		o.h.releaseLive(o.contact, o.link)
	}
	if o.quiet != nil {
		o.letGo()
	}
}

func (o *linkOffer) letGo() {
	o.h.live.mu.Lock()
	defer o.h.live.mu.Unlock()
	o.quiet.held = false
}
