package hub

import (
	"context"
	"errors"
	"maps"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// A relay holds relayPlaceLimit connections of one workspace, in all its
// spaces together. A post to many contacts used to start every call at
// once, and most were refused (#821). Now a call over a relay stays in line
// while this side has all its places there taken.
const (
	relayPlaceLimit = 16
	// callbackHold is how long the place of a knock stays free for the call
	// it asks for.
	callbackHold = time.Second
	// placeProbe lets one call through although no place is known to be
	// free, when none has become free for so long.
	placeProbe = 30 * time.Second
	// A relay takes 60 attempts of a workspace in a minute, refused ones too;
	// calls get relayAttemptsMax of them. From relayAttemptsScarce on, calls without a message
	// wait for the next minute. One with a message may need two: a knock and
	// the call it asks for.
	relayAttemptsMax    = 60 - relayAttemptsListen
	relayAttemptsScarce = 30
	attemptsPerMessage  = 2
	// relayAttemptsListen stay free to open a lost listen slot again: without
	// it nobody can call this side.
	relayAttemptsListen = 2
	// shortAccept is how long a call waits for its answer while others are
	// in line: machines that don't answer would hold up all the rest. Within
	// fullAcceptAfter the contact's next call waits as long as any.
	shortAccept     = 4 * time.Second
	fullAcceptAfter = 10 * time.Minute
)

// errGaveWay is a call that ended early for the others in line. It says
// nothing about the machine called.
var errGaveWay = errors.New("no answer yet, and others are waiting")

// relayPlaces counts this workspace's connections at each relay, by its ID:
// listen slots, calls and accepted calls, from the attempt to the close.
// Safe from any goroutine.
type relayPlaces struct {
	freed  func()       // a place became free; called without the lock
	line   atomic.Int32 // asked sessions the worker left in line
	unsent atomic.Int32 // contacts in line that wait for a message, while places or attempts are scarce

	mu      sync.Mutex
	relays  map[string]*relayUse
	gaveWay map[string]time.Time // when a contact's call last had the short wait
	// lastRelay is where a connection with a contact was last tried.
	lastRelay map[string]string
}

// relayUse is what one relay holds of this workspace.
type relayUse struct {
	open  int
	tries minuteCount           // attempts in the relay's current minute, roughly
	again *time.Timer           // wakes the line when that minute is over
	moved time.Time             // when the last place was taken, one became free, or a probe went
	holds map[string]*placeHold // by the contact expected to call back
	// granted are the places of sessions that may start and haven't called
	// yet, by contact.
	granted  map[string]func()
	with     map[string]int // how many of the places are for each contact
	squeezed squeeze
}

type placeHold struct {
	free  func()
	timer *time.Timer
}

// at is the relay's use; the caller holds p.mu.
func (p *relayPlaces) at(relay string) *relayUse {
	u := p.relays[relay]
	if u == nil {
		u = &relayUse{holds: map[string]*placeHold{}, granted: map[string]func(){}, with: map[string]int{}}
		if p.relays == nil {
			p.relays = map[string]*relayUse{}
		}
		p.relays[relay] = u
	}
	return u
}

// take counts one more connection until free is called; more than once does
// no harm. It never refuses: what already runs isn't held up here. A call
// to contact, "" for none, gets the place granted for it.
func (p *relayPlaces) take(relay, contact string) (free func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	u := p.at(relay)
	u.tried(time.Now())
	if granted := u.granted[contact]; granted != nil {
		delete(u.granted, contact)
		return granted
	}
	return p.occupy(relay, contact)
}

// grant is room for a session with contact, and keeps its place until it
// calls or ends.
func (p *relayPlaces) grant(relay, contact string, message bool, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.room(relay, message, now) {
		return false
	}
	if u := p.at(relay); u.granted[contact] == nil {
		u.granted[contact] = p.occupy(relay, contact)
	}
	return true
}

// ended gives back what a session with contact was granted and never used.
func (p *relayPlaces) ended(contact string) {
	var unused []func()
	p.mu.Lock()
	for _, u := range p.relays {
		if free := u.granted[contact]; free != nil {
			delete(u.granted, contact)
			unused = append(unused, free)
		}
	}
	p.mu.Unlock()
	for _, free := range unused {
		free()
	}
}

// admits: a call from contact finds a place. Declining one that doesn't
// costs no attempt, while the relay's refusal does. A call nobody asked for
// leaves enough attempts for the messages in line: it mostly brings a
// receipt, and its caller tries again soon. The caller holds p.mu.
func (p *relayPlaces) admits(relay, contact string, now time.Time) bool {
	u := p.at(relay)
	if u.holds[contact] != nil {
		return u.tries.at(now).n < relayAttemptsMax
	}
	kept := attemptsPerMessage * int(p.unsent.Load())
	return u.open < relayPlaceLimit && u.spoken(now)+kept < relayAttemptsMax
}

// tried counts an attempt. A place that is only held is none.
func (u *relayUse) tried(now time.Time) {
	u.tries = u.tries.at(now)
	u.tries.n++
}

// occupy takes a place, with or without an attempt; the caller holds p.mu.
func (p *relayPlaces) occupy(relay, contact string) (free func()) {
	u := p.at(relay)
	u.open++
	u.with[contact]++
	if p.lastRelay == nil {
		p.lastRelay = map[string]string{}
	}
	p.lastRelay[contact] = relay
	if u.open == relayPlaceLimit {
		u.moved = time.Now()
	}
	return sync.OnceFunc(func() { p.leave(relay, contact) })
}

func (p *relayPlaces) leave(relay, contact string) {
	p.mu.Lock()
	u := p.at(relay)
	u.open--
	if u.with[contact]--; u.with[contact] <= 0 {
		delete(u.with, contact)
	}
	u.moved = time.Now()
	p.mu.Unlock()
	if p.freed != nil {
		p.freed()
	}
}

// room: a call through relay may start now; message says that it carries
// one. With every place taken it may only as a probe: the count could be
// wrong, and nothing may wait forever. The caller holds p.mu.
func (p *relayPlaces) room(relay string, message bool, now time.Time) bool {
	u := p.at(relay)
	if !u.triesLeft(message, now) {
		p.wakeNextMinute(u, now)
		return false
	}
	if u.open < relayPlaceLimit {
		return true
	}
	if now.Sub(u.moved) < placeProbe {
		return false
	}
	u.moved = now
	return true
}

// spoken is how many attempts of this minute are made or promised. A session
// that was granted a place may turn out to be a knock, and need the call it
// asks for too.
func (u *relayUse) spoken(now time.Time) int {
	n := u.tries.at(now).n + len(u.holds)
	for contact := range u.granted {
		n += attemptsPerMessage
		if u.holds[contact] != nil {
			n-- // that call is counted
		}
	}
	return n
}

func (u *relayUse) triesLeft(message bool, now time.Time) bool {
	if message {
		return u.spoken(now)+attemptsPerMessage <= relayAttemptsMax
	}
	return u.spoken(now) < relayAttemptsScarce
}

// wakeNextMinute has the line looked at again once the attempts count anew;
// the caller holds p.mu.
func (p *relayPlaces) wakeNextMinute(u *relayUse, now time.Time) {
	if u.again != nil || p.freed == nil {
		return
	}
	u.again = time.AfterFunc(u.tries.since.Add(messageBackoffMin).Sub(now), func() {
		p.mu.Lock()
		u.again = nil
		p.mu.Unlock()
		p.freed()
	})
}

// scarce: at some relay the places or the attempts run out, so it matters
// who calls first.
func (p *relayPlaces) scarce(now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, u := range p.relays {
		if u.open >= relayPlaceLimit-messageSyncs || !u.triesLeft(false, now) {
			return true
		}
	}
	return false
}

// hold keeps a place for contact's call. Whoever knocks takes it before,
// and says with settle how the knock went: a call may follow for a moment,
// or none will.
func (p *relayPlaces) hold(relay, contact string) (settle func(knocked bool)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	u := p.at(relay)
	if u.holds[contact] != nil {
		return func(bool) {} // the one there is does for both
	}
	held := &placeHold{free: p.occupy(relay, contact)}
	u.holds[contact] = held
	return func(knocked bool) {
		if !knocked {
			p.endHold(relay, contact, held)
			return
		}
		p.expire(relay, contact, held)
	}
}

// expire ends held in a moment, unless the call has come by then.
func (p *relayPlaces) expire(relay, contact string, held *placeHold) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.at(relay).holds[contact] == held {
		held.timer = time.AfterFunc(callbackHold, func() { p.endHold(relay, contact, held) })
	}
}

func (p *relayPlaces) endHold(relay, contact string, held *placeHold) {
	p.mu.Lock()
	holds := p.at(relay).holds
	if holds[contact] != held {
		p.mu.Unlock()
		return // the call took it over
	}
	delete(holds, contact)
	p.mu.Unlock()
	held.free()
}

// accept is take for a call from contact, which gets the place held for it;
// not ok when there is none for it. Looking and taking are one step: many
// calls come in at once, and all would see the last place.
func (p *relayPlaces) accept(relay, contact string, now time.Time) (free func(), ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.admits(relay, contact, now) {
		return nil, false
	}
	u := p.at(relay)
	u.tried(now)
	held := u.holds[contact]
	if held == nil {
		return p.occupy(relay, contact), true
	}
	delete(u.holds, contact)
	if held.timer != nil {
		held.timer.Stop()
	}
	return held.free, true
}

// patience bounds the wait for contact's answer when others are in line, by
// shortAccept with errGaveWay as the cause.
func (p *relayPlaces) patience(ctx context.Context, contact string, now time.Time) (context.Context, context.CancelFunc) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.line.Load() == 0 || now.Sub(p.gaveWay[contact]) < fullAcceptAfter {
		return context.WithCancel(ctx)
	}
	if p.gaveWay == nil {
		p.gaveWay = map[string]time.Time{}
	}
	maps.DeleteFunc(p.gaveWay, func(_ string, at time.Time) bool { return now.Sub(at) >= fullAcceptAfter })
	p.gaveWay[contact] = now
	return context.WithTimeoutCause(ctx, shortAccept, errGaveWay)
}

// answered: contact took the call, so its next one may be short again.
func (p *relayPlaces) answered(contact string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.gaveWay, contact)
}

// placedConn gives its place back when it closes.
type placedConn struct {
	net.Conn
	free func()
}

func (c placedConn) Close() error {
	defer c.free()
	return c.Conn.Close()
}

// placed is conn holding a place, or gives the place back with the error.
func placed(conn net.Conn, err error, free func()) (net.Conn, error) {
	if err != nil {
		free()
		return nil, err
	}
	return placedConn{conn, free}, nil
}

// callPass is one walk along the line of those to call.
type callPass struct {
	h    *Hub
	ctx  context.Context
	full map[turnedAway]bool
}

// turnedAway is a relay that had no place for a call, with a message or
// without one. The last attempts of a minute are for messages only.
type turnedAway struct {
	relay   string
	message bool
}

func (h *Hub) newCallPass(ctx context.Context) callPass {
	return callPass{h, ctx, map[turnedAway]bool{}}
}

// may: a session may start now. It stays in line while it would go through
// a relay that has no place for this workspace. A place that becomes free
// during the walk goes to nobody further back: the next walk begins at the
// front.
func (c callPass) may(j syncJob) bool {
	now := time.Now()
	if c.free(now) || c.h.Live(j.contact) {
		return true
	}
	relay, ok := c.h.relayTo(c.ctx, j.contact)
	if !ok {
		return true
	}
	return c.mayThrough(relay, j.contact, c.h.outbox(j.contact, 0).messagesWaiting(c.ctx), now)
}

// free: no relay is short of places, and none turned anybody away.
func (c callPass) free(now time.Time) bool {
	return !c.h.places.scarce(now) && len(c.full) == 0
}

func (c callPass) mayThrough(relay, contact string, message bool, now time.Time) bool {
	if c.full[turnedAway{relay, true}] || c.full[turnedAway{relay, message}] {
		return false
	}
	if !c.h.places.grant(relay, contact, message, now) {
		c.full[turnedAway{relay, message}] = true
		return false
	}
	return true
}

// relayTo is the relay a session with contact would go through, if any.
func (h *Hub) relayTo(ctx context.Context, contact string) (relay string, ok bool) {
	_, routes, err := h.noticeRoute(ctx, contact)
	if err != nil || len(routes) == 0 {
		return "", false // its session finds out why
	}
	route, ok := parseRelayDestination(routes[0])
	return route.relay, ok
}

// callRank says who calls first when there is no place for all: contacts
// that wait for a direct message, then those with one of a room.
func (h *Hub) callRank(ctx context.Context, contact string) int {
	if !h.places.scarce(time.Now()) {
		return rankNone
	}
	all, direct, err := h.store.PeerMessages().WaitingKinds(ctx, contact)
	switch {
	case err != nil || all == 0:
		return rankNone
	case direct == 0:
		return rankRoom
	}
	return rankDirect
}

// holdCallback keeps a place for the call a knock at contact asks for.
func (h *Hub) holdCallback(contact string, routes []string) (settle func(knocked bool)) {
	route, ok := parseRelayDestination(routes[0])
	if !ok {
		return func(bool) {}
	}
	return h.places.hold(route.relay, contact)
}
