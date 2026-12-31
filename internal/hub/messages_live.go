package hub

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/pairtask/pairtask/internal/peer/firstcontact"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

// Live links (#222): after its first round a session between two workspaces
// that both speak messaging.LiveVersion stays open, so a message leaves the
// moment it is queued on either side. Each side keeps at most liveLinks open,
// dialed and served together: a relay gives a workspace 16 connections, its
// slot included, and with all of them held by links no pairing, notice or
// short round gets through (#797). A link is the contact's only one: the
// dialer opens no second, and the dialed side lets a reconnection replace a
// link it still holds.

const (
	liveLinks = 12
	// LiveHeartbeat is the dialer's ping while idle, under the relays' 30 s
	// idle limit.
	LiveHeartbeat = 15 * time.Second
	// liveRotate is what a link carries either way before the dialer
	// reconnects: with a round's worst case on top it stays under the
	// relays' 1 MiB per direction.
	liveRotate     = 384 << 10
	liveMaxAge     = time.Hour
	liveFirstRetry = time.Second // a link that drops is redialled within this
	liveBackoffMax = time.Minute
	// liveRetriesMax bounds the quick redials of a link that dropped (about
	// three minutes of them); after that the contact waits for the poll,
	// whose backoff grows to an hour, so an unreachable contact or relay is
	// never hammered.
	liveRetriesMax = 8
)

func liveTiming() messaging.LinkTiming {
	return messaging.LinkTiming{Round: MessageBudget, Grace: PairingGrace, Heartbeat: LiveHeartbeat,
		Rotate: liveRotate, MaxAge: liveMaxAge}
}

// liveLink is one open link's handle: its contact, its wake token and its
// stop.
type liveLink struct {
	contact  string
	wake     chan struct{}
	stop     chan struct{}
	stopOnce sync.Once
	serving  bool
	token    dialToken // a dialled link's: what its end records under
	// The rest is guarded by liveWiring.mu (live_room.go).
	inRound bool      // a round runs
	talked  time.Time // when the two sides last said something, at first when it opened
	held    bool      // an offer counts on its place
	gaveWay bool      // it made room for another contact's link
}

// poke hands the link a wake token, unless one is waiting already.
func (l *liveLink) poke() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

func (l *liveLink) halt() { l.stopOnce.Do(func() { close(l.stop) }) }

// halted: the link was told to stop (a pause, an unpair).
func (l *liveLink) halted() bool {
	select {
	case <-l.stop:
		return true
	default:
		return false
	}
}

// liveWiring is the hub's open links; safe from any goroutine.
type liveWiring struct {
	mu       sync.Mutex
	links    map[string]*liveLink
	open     int // dialed and served together
	failures map[string]int
	pending  map[string]scheduled // contacts with a quick redial scheduled: at most one each
	squeezed squeeze              // fewer links than liveLinks for a while (live_squeeze.go)
	gen      uint64               // numbers each scheduled redial, so a stale one is told apart
	// after schedules a quick redial; nil is time.AfterFunc. Tests replace it.
	after func(time.Duration, func()) stopper
}

func (w *liveWiring) ready() {
	if w.links == nil {
		w.links, w.failures, w.pending = map[string]*liveLink{}, map[string]int{}, map[string]scheduled{}
	}
}

// beginMessages claims a contact for one round of messages, which reads
// whatever was asked for so far. A control session only claims the contact:
// it carries no messages, so what was asked for stays asked for.
func (h *Hub) beginMessages(contact string) (end func(moved bool), ok bool) {
	end, ok = h.claimContact(contact)
	if ok {
		h.door(contact).roundTaken()
	}
	return end, ok
}

// claimLive claims a link for contact and wakes it with what its first round
// missed. It looks for that once the link can be found, so SyncMessages
// meets one or the other.
func (h *Hub) claimLive(contact string, serving bool) (*liveLink, bool) {
	return h.awake(h.registerLive(linkWish{contact, serving}))
}

// linkWish is a link wanted for contact, serving when the contact dialed.
type linkWish struct {
	contact string
	serving bool
}

// awake passes on a link just registered, nil if there was no place.
func (h *Hub) awake(l *liveLink) (*liveLink, bool) {
	if l == nil {
		return nil, false
	}
	h.asked.wake(l)
	return l, true
}

// registerLive takes a link's slot. The dialing side never opens a
// second; the dialed side replaces one still open, since only a dialer that
// lost its link reconnects. Either side needs a free slot.
func (h *Hub) registerLive(l linkWish) *liveLink {
	h.live.mu.Lock()
	defer h.live.mu.Unlock()
	return h.register(l)
}

// register is registerLive under liveWiring.mu.
func (h *Hub) register(want linkWish) *liveLink {
	w := &h.live
	w.ready()
	if h.paused.Load() {
		return nil // paused (#492); checked under the lock dropAllLive takes
	}
	old := w.links[want.contact]
	if old != nil && !want.serving {
		return nil
	}
	// A replacement reuses the capacity of the link it halts.
	if old == nil && w.open >= w.most(h.contactNow()) {
		return nil
	}
	w.open++
	if old != nil {
		old.halt()
	}
	l := &liveLink{contact: want.contact, wake: make(chan struct{}, 1), stop: make(chan struct{}), serving: want.serving,
		talked: h.contactNow()}
	w.links[want.contact] = l
	return l
}

// releaseLive frees a link's slot, and its contact unless a newer link
// replaced it, then tells the operator, so a reload sees the registry as it
// now is.
func (h *Hub) releaseLive(contact string, l *liveLink) {
	w := &h.live
	w.mu.Lock()
	gaveWay := l.gaveWay
	if !gaveWay { // else its place is free already
		w.open--
	}
	if w.links[contact] == l {
		delete(w.links, contact)
	}
	w.mu.Unlock()
	h.MessagesChanged(contact)
	if gaveWay && h.asked.has(contact) {
		h.SyncMessages(contact) // asked for as the link gave way
	}
}

// wakeLive hands a token to contact's open link, if there is one.
func (h *Hub) wakeLive(contact string) bool {
	w := &h.live
	w.mu.Lock()
	defer w.mu.Unlock()
	l := w.links[contact]
	if l == nil {
		return false
	}
	l.poke()
	return true
}

// RoundOver asks for another round when this one was full of something.
func (h *Hub) RoundOver(contact string, r messaging.Result) {
	if r.Full() {
		h.askAgain(contact)
	}
}

// askAgain asks the contact's live link, or the next one, for another round:
// after one that failed, or that couldn't carry everything. It asks for no
// dial: an ended link's redial and backoff decide that.
func (h *Hub) askAgain(contact string) {
	h.asked.set(contact, true)
	h.wakeLive(contact)
}

// Live reports whether a link with contact is open.
func (h *Hub) Live(contact string) bool {
	w := &h.live
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.links[contact] != nil
}

// FirstRound is what a link's first round settled: what it moved, counted
// towards rotation, and the version both sides agreed, which every later
// round keeps.
type FirstRound struct {
	Carried *messaging.Counted
	Version byte
	// Store is the store the first round was admitted with (#276): the link
	// goes on with it, never with another.
	Store messaging.Store
}

// link is a contact's live link over a connection's frames.
func (h *Hub) link(open func(context.Context) messaging.Frames, l *liveLink, first FirstRound) *messaging.Link {
	contact := l.contact
	link := &messaging.Link{
		Session: messaging.Session{Store: first.Store, Contact: contact, Now: h.pair.cfg.Clock, Version: first.Version},
		Open:    open,
		Wake:    l.wake,
		Begin: func() (func(messaging.Result, error), bool) {
			end, ok := h.answerMessages(contact)
			if !ok {
				return nil, false
			}
			h.roundBegins(l)
			return func(r messaging.Result, err error) {
				h.roundEnds(l, r.Talked())
				end(r.Moved())
				h.afterRoomRound(contact, r)
				h.ConsentConflicts(contact, r.ConsentConflicts)
				h.RoundOver(contact, r)
				if err != nil {
					h.askAgain(contact)
					return
				}
				h.recordRound(l) // LastSuccess is a completed round
			}, true
		},
		Confirmed: func() bool { return fenceHolds(first.Store) && !h.spaceHeldNow(contact) },
		More:      func() bool { return h.hasOutgoing(l, first.Version) },
		Timing:    liveTiming(),
	}
	if c := first.Carried; c != nil {
		link.Carried.Sent, link.Carried.Recv = c.SentBytes, c.RecvBytes
	}
	return link
}

// fenceHolds: the link's admitted store is still at its contact's
// generation; a link without one ends before its first round.
func fenceHolds(s messaging.Store) bool {
	f, ok := s.(interface{ FenceHolds(context.Context) bool })
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), PairingGrace)
	defer cancel()
	return f.FenceHolds(ctx)
}

// dropLive halts the contact's live link, whichever side dialled it: after
// a pause, the fence already keeps it from changing anything (#276).
func (h *Hub) dropLive(contact string) {
	w := &h.live
	w.mu.Lock()
	l := w.links[contact]
	w.mu.Unlock()
	if l != nil {
		l.halt()
	}
}

// hasOutgoing: messages or read receipts still to send over the link.
func (h *Hub) hasOutgoing(l *liveLink, version byte) bool {
	ctx, cancel := context.WithTimeout(context.Background(), PairingGrace)
	defer cancel()
	return h.outbox(l.contact, version).waiting(ctx)
}

// outbox is what this side still has to send one contact.
type outbox struct {
	s       *store.PeerMessages
	contact string
	now     time.Time
	version byte // the link's version, zero outside a link
}

func (h *Hub) outbox(contact string, version byte) outbox {
	return outbox{h.store.PeerMessages(), contact, h.pair.cfg.Clock(), version}
}

// waiting: messages, read receipts, file pulls, room leaves and joins,
// claims or review outcomes still to send.
func (o outbox) waiting(ctx context.Context) bool {
	for _, some := range []func(context.Context) bool{o.messagesWaiting, o.readsWaiting, o.pullsWaiting, o.roomNewsWaiting, o.claimsWaiting, o.outcomesWaiting} {
		if some(ctx) {
			return true
		}
	}
	return false
}

func (o outbox) messagesWaiting(ctx context.Context) bool {
	queued, err := o.s.Offer(ctx, o.contact, o.now, messaging.Limit{Count: 1, Bytes: messaging.SessionBytes})
	return err == nil && len(queued) > 0
}

// readsWaiting: receipts of the operator or of agents, still to send.
func (o outbox) readsWaiting(ctx context.Context) bool {
	if reads, err := o.s.PendingReads(ctx, o.contact, 1); err == nil && len(reads) > 0 {
		return true
	}
	reads, err := o.s.PendingAgentReads(ctx, o.contact, 1)
	if err != nil || len(reads) == 0 {
		return false
	}
	// Knocks and polls go by the last round. A live link knows for sure.
	if o.version != 0 {
		return o.version >= messaging.RoutingVersion
	}
	return o.s.CheckVersion(ctx, o.contact, messaging.RoutingVersion) == nil
}

// pullsWaiting: a file still being fetched, of which another round pulls
// more (#640).
func (o outbox) pullsWaiting(ctx context.Context) bool {
	pulls, err := o.s.PendingPulls(ctx, o.contact, 1, o.now)
	return err == nil && len(pulls) > 0
}

func (o outbox) outcomesWaiting(ctx context.Context) bool {
	outcomes, err := o.s.PendingOutcomes(ctx, o.contact, 1)
	return err == nil && len(outcomes) > 0
}

// roomNewsWaiting: a leave of the contact's room, or a request to join one,
// or the answer to one, still to send.
func (o outbox) roomNewsWaiting(ctx context.Context) bool {
	if leaves, err := o.s.PendingRoomLeaves(ctx, o.contact, 1); err == nil && len(leaves) > 0 {
		return true
	}
	joins, err := o.s.PendingRoomJoins(ctx, o.contact, 1)
	return err == nil && len(joins) > 0
}

// claimsWaiting: claims of agents here on the contact's messages, or where
// the claims in a room here stand, still to tell it.
func (o outbox) claimsWaiting(ctx context.Context) bool {
	if notices, err := o.s.PendingClaimNotices(ctx, o.contact, 1); err == nil && len(notices) > 0 {
		return true
	}
	states, err := o.s.RoomClaimsWaiting(ctx, o.contact)
	return err == nil && states
}

// runLink keeps a link until it ends or is stopped. Its opening and its
// end are news to the operator: messages leave at once only while it's up.
func (h *Hub) runLink(ctx context.Context, l *liveLink, run func(context.Context) error) error {
	h.MessagesChanged(l.contact) // its end is announced by releaseLive, once the registry says so
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-l.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	return run(ctx)
}

// dialedLink is a connection whose first round agreed to stay open.
type dialedLink struct {
	conn  *firstcontact.Conn
	link  *liveLink
	first FirstRound
}

// goLive keeps a dialed link in its own goroutine, so the sync slot that
// opened it is free again, and reconnects when it ends. A round got
// through, so the contact's reconnection backoff starts again.
func (h *Hub) goLive(ctx context.Context, d *dialedLink) {
	w := &h.live
	w.mu.Lock()
	w.ready()
	delete(w.failures, d.link.contact)
	w.cancelRedial(d.link.contact) // back up: the old outage's timer is moot
	w.mu.Unlock()
	if !h.pair.workers.Go(func() {
		defer d.conn.Close()
		open := func(ctx context.Context) messaging.Frames { return d.conn.MessageFrames(ctx) }
		err := h.runLink(ctx, d.link, h.link(open, d.link, d.first).RunDialer)
		h.releaseLive(d.link.contact, d.link)
		h.afterLink(ctx, d.link, err)
	}) {
		d.conn.Close() // shutdown began: the link isn't kept
		h.releaseLive(d.link.contact, d.link)
	}
}

// afterLink reconnects: at once after a rotation, within a second after the
// first drop, then backing off up to a minute.
func (h *Hub) afterLink(ctx context.Context, l *liveLink, err error) {
	contact := l.contact
	if ctx.Err() != nil || h.madeRoom(l) {
		return // the poll goes on with a contact whose link gave way
	}
	if errors.Is(err, messaging.ErrRotate) {
		h.SyncMessages(contact)
		return
	}
	h.logSession("message link ended", contact, err)
	ended := failedWith(l.token, err)
	ended.active = true
	if !h.recordDial(contact, ended) {
		h.SyncMessages(contact) // halted or fenced by a pairing change: redial at once, where the contact is now
		return
	}
	h.scheduleRedial(contact)
}

// liveDelay counts one more failure for contact and is the wait before
// redialling it.
func (h *Hub) liveDelay(contact string) time.Duration {
	w := &h.live
	w.mu.Lock()
	w.ready()
	w.failures[contact]++
	failures := w.failures[contact]
	w.mu.Unlock()
	return redialWait(failures)
}
