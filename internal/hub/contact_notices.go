package hub

import (
	"context"
	"errors"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/peer/firstcontact"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// Contact notices (#276, D3/D8/D9). A local pause, resume or unpair queues
// one notice; the message worker attempts it right after the change, at
// start and on each tick while it is due, in a control session it dials
// whenever this side holds the peer's address, whichever side normally
// dials. A contact has at most one session at a time, message or control,
// and at most one control session, either role, per messageBackoffMin; the
// notice's own schedule is the durable one.

// errControlTooSoon refuses a control session within the contact's bound.
var errControlTooSoon = errors.New("a control session with this contact ran within the last minute")

// noticesDue asks the worker for a notice pass at once. Safe from any
// goroutine; it never blocks.
func (h *Hub) noticesDue() {
	h.msgs.init()
	select {
	case h.msgs.notices <- struct{}{}:
	default: // a pass is asked for already
	}
}

// noticePass starts an attempt at every notice due now; one without a free
// slot stays due for the next pass.
func (h *Hub) noticePass(ctx context.Context, pool *syncPool) {
	due, err := h.store.PeerMessages().PendingNotices(ctx, h.pair.cfg.Clock())
	if err != nil {
		h.log.Warn("contact notices unreadable", "err", err)
		return
	}
	for _, n := range due {
		pool.ask(h.noticeJob(ctx, n.Contact))
	}
}

func (h *Hub) noticeJob(ctx context.Context, contact string) syncJob {
	return syncJob{key: "notice " + contact, contact: contact, run: func() {
		defer h.places.ended(contact)
		h.deliverDueNotice(ctx, contact)
	}}
}

// deliverDueNotice attempts the notice contact is owed when its turn comes:
// a pause that waited in line may be a resume by now, or be settled.
func (h *Hub) deliverDueNotice(ctx context.Context, contact string) {
	due, err := h.store.PeerMessages().PendingNotices(ctx, h.pair.cfg.Clock())
	if err != nil {
		h.log.Warn("contact notices unreadable", "err", err)
		return
	}
	for _, n := range due {
		if n.Contact == contact {
			h.deliverNotice(ctx, n)
			return
		}
	}
}

// deliverNotice attempts n when this side holds the peer's address and no
// other session with the contact runs.
func (h *Hub) deliverNotice(ctx context.Context, n store.NoticeDue) {
	l := h.beginLookup(n)
	if l == nil {
		return
	}
	c, routes, err := h.noticeRoute(ctx, n.Contact)
	if !h.endLookup(n.Contact, l, err) {
		return
	}
	if len(routes) == 0 {
		if h.firstUnreached(n) {
			h.log.Info("contact notice waits: no way to reach the contact right now", "contact", protocol.ShortKey(n.Contact))
		}
		return // it stays pending: the peer learns when it next connects
	}
	end, free := h.claimForNotice(n)
	if !free {
		return
	}
	defer end(false)
	h.controlDial(ctx, c, routes, n.Gen)
}

// firstUnreached: n finds no route for the first time. The log says so once,
// not at every tick while a contact has no address.
func (h *Hub) firstUnreached(n store.NoticeDue) bool {
	w := &h.msgs
	w.init()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.unreached[n.Contact] == n.Gen {
		return false
	}
	w.unreached[n.Contact] = n.Gen
	return true
}

// claimForNotice claims n's contact, from a knock too: that began before the
// change the notice tells of, and doesn't carry it (#797).
func (h *Hub) claimForNotice(n store.NoticeDue) (end func(moved bool), ok bool) {
	end, ok = h.claimOrOweNotice(n.Contact)
	if ok || !h.door(n.Contact).knockOver() {
		return end, ok
	}
	return h.claimOrOweNotice(n.Contact)
}

// claimOrOweNotice claims contact. One that is busy is owed its notice,
// which is tried again when the session that runs has ended (#799).
func (h *Hub) claimOrOweNotice(contact string) (end func(moved bool), ok bool) {
	w := &h.msgs
	w.init()
	w.mu.Lock()
	w.owedNotice[contact] = true // before looking, so no end falls in between
	w.mu.Unlock()
	end, ok = h.claimContact(contact)
	if ok {
		w.mu.Lock()
		delete(w.owedNotice, contact)
		w.mu.Unlock()
	}
	return end, ok
}

// noticeContact is the contact when this side can dial it, and where: its
// saved address, else every route a space both are in says it has now, in
// the space's order. A side that answered a space connect keeps no address
// of its own, and its notice would otherwise wait for the peer to dial
// (#531). The space's routes are for this attempt only: nothing is stored.
func (h *Hub) noticeContact(ctx context.Context, contact string) (peer.Contact, []string, bool) {
	c, routes, err := h.noticeRoute(ctx, contact)
	return c, routes, err == nil && len(routes) > 0
}

// noticeRoute is noticeContact with err when a space couldn't say, so that
// asking again soon may help. No route and no error: there is none.
func (h *Hub) noticeRoute(ctx context.Context, contact string) (peer.Contact, []string, error) {
	if !h.canDial() {
		return peer.Contact{}, nil, nil
	}
	c, found, err := h.store.Contact(ctx, contact)
	if err != nil || !found {
		return peer.Contact{}, nil, err
	}
	if c.Destination != "" {
		return c, []string{c.Destination}, nil
	}
	routes, err := h.spaceRoutes(ctx, contact)
	if len(routes) > 0 {
		err = nil // one space knows a route, whatever the others said
	}
	return c, routes, err
}

// lookupWaits are the pauses before a failed lookup of a contact's route is
// repeated (#804). After the last one its notice is left to the ticks.
var lookupWaits = []time.Duration{time.Second, 3 * time.Second, 9 * time.Second}

// routeLookup is how looking up a contact's route goes for its notice gen.
type routeLookup struct {
	gen    int64
	failed int  // in a row
	taken  bool // a lookup runs, or the next one is due soon
}

// beginLookup takes the lookup of n's route, nil when it is taken: a pass
// that something else asked for leaves it alone. A newer notice starts afresh;
// an older one, read before the change that made the newer, is outdated. A
// contact's generation only rises, also when it pairs again.
func (h *Hub) beginLookup(n store.NoticeDue) *routeLookup {
	w := &h.msgs
	w.init()
	w.mu.Lock()
	defer w.mu.Unlock()
	l := w.lookups[n.Contact]
	if l == nil || l.gen < n.Gen {
		l = &routeLookup{gen: n.Gen}
		w.lookups[n.Contact] = l
	}
	if l.taken || l.gen > n.Gen {
		return nil
	}
	l.taken = true
	return l
}

// endLookup says how l went: err when a space couldn't say, and then it is
// tried again after the next pause, if one is left. current is false when a
// newer notice took l's place meanwhile, whose own lookup counts.
func (h *Hub) endLookup(contact string, l *routeLookup, err error) (current bool) {
	pause, again, current := h.msgs.settleLookup(contact, l, err)
	if again {
		h.authority.after(pause, func() { h.msgs.lookNow(contact, l) })
	}
	return current
}

func (w *messageWiring) settleLookup(contact string, l *routeLookup, err error) (pause time.Duration, again, current bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.lookups[contact] != l {
		return 0, false, false
	}
	if err == nil {
		l.failed = 0
	}
	if err == nil || l.failed == len(lookupWaits) {
		l.taken = false
		return 0, false, true
	}
	l.failed++ // and l stays taken until the pause is over
	return lookupWaits[l.failed-1], true, true
}

// lookNow ends l's pause and asks for contact's notice, unless a newer one
// took its place. No other contact's notice is touched.
func (w *messageWiring) lookNow(contact string, l *routeLookup) {
	w.mu.Lock()
	l.taken = false
	current := w.lookups[contact] == l
	w.mu.Unlock()
	if current {
		w.requests.postNotice(contact)
	}
}

// controlDial runs one dialled control session with c at the first of
// routes that answers, within the contact's bound, and records the attempt
// once: on the notice that went out, else on scheduled, the notice it was
// for (0: none). The caller holds the contact's claim. A knock uses
// the returned error to distinguish a temporary relay refusal.
func (h *Hub) controlDial(ctx context.Context, c peer.Contact, routes []string, scheduled int64) error {
	if !h.takeControl(c.IdentityKey) {
		return nil
	}
	call, callCtx := h.startCall(ctx, c.IdentityKey)
	run, err := h.dialControl(callCtx, c, routes)
	if h.endCall(c.IdentityKey, call) && run.empty() {
		return nil // the contact's own session takes its place, and carries this side's notice too
	}
	if err != nil {
		h.logSession("control session failed", c.IdentityKey, err)
	}
	tried := scheduled != 0 && err != nil // a notice, in vain
	if run.empty() && !tried {
		h.door(c.IdentityKey).returnControl()
	}
	h.controlEnded(ctx, run, scheduled)
	return err
}

// controlCall is a control session this side is dialing.
type controlCall struct {
	cancel  context.CancelFunc
	yielded bool // dropped for the one the contact dials
}

func (h *Hub) startCall(ctx context.Context, contact string) (*controlCall, context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	call := &controlCall{cancel: cancel}
	h.msgs.mu.Lock()
	defer h.msgs.mu.Unlock()
	h.msgs.calls[contact] = call
	return call, ctx
}

// endCall forgets the call and says whether it yielded. One that did hands
// its place in the contact's bound to the session it yielded to, once.
func (h *Hub) endCall(contact string, call *controlCall) (yielded bool) {
	call.cancel()
	w := &h.msgs
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.calls, contact)
	if call.yielded {
		w.handed[contact] = true
	}
	return call.yielded
}

// beginControl claims contact for a control session it dialed. When this
// side is dialing one to it too, each would find the other busy (#799,
// #803), so the one from the lower key counts: it carries the notices of
// both sides. The higher key drops its own call, and the contact is free
// once that has ended.
func (h *Hub) beginControl(contact string) (end func(moved bool), ok bool) {
	end, ok = h.claimContact(contact)
	if !ok && contact < h.identity.Fingerprint() {
		h.yieldCall(contact)
	}
	return end, ok
}

func (h *Hub) yieldCall(contact string) {
	h.msgs.mu.Lock()
	defer h.msgs.mu.Unlock()
	if call := h.msgs.calls[contact]; call != nil {
		call.yielded = true
		call.cancel()
	}
}

// takeControl admits a control session with contact unless one was
// admitted within messageBackoffMin, and marks it.
func (h *Hub) takeControl(contact string) bool {
	w := &h.msgs
	w.init()
	w.mu.Lock()
	defer w.mu.Unlock()
	now := h.pair.cfg.Clock()
	if now.Before(w.lastControl[contact].Add(messageBackoffMin)) {
		return false
	}
	w.lastControl[contact] = now
	delete(w.handed, contact) // a place handed over belongs to the minute before
	return true
}

// takeHanded takes the place a call of this side handed over in the last
// minute. The bound still counts from when that call began, however the
// session that takes it ends.
func (h *Hub) takeHanded(contact string) bool {
	w := &h.msgs
	w.mu.Lock()
	defer w.mu.Unlock()
	handed := w.handed[contact]
	delete(w.handed, contact)
	return handed && h.pair.cfg.Clock().Before(w.lastControl[contact].Add(messageBackoffMin))
}

// dialControl dials c on ControlALPN and runs the dialing side. The network
// is bounded by MessageBudget; the store is given PairingGrace beyond it.
func (h *Hub) dialControl(ctx context.Context, c peer.Contact, routes []string) (controlRun, error) {
	netCtx, cancelNet := context.WithTimeout(ctx, MessageBudget)
	defer cancelNet()
	storeCtx, cancelStore := context.WithTimeout(context.WithoutCancel(ctx), MessageBudget+PairingGrace)
	defer cancelStore()
	failed := controlRun{contact: c.IdentityKey}
	admitted, err := h.store.PeerMessages().AdmitControl(storeCtx, c.IdentityKey)
	if err != nil {
		return failed, err
	}
	conn, err := h.openControl(netCtx, c, routes)
	if err != nil {
		return failed, err
	}
	defer conn.Close()
	s := &noticeStore{ControlStore: admitted, contact: c.IdentityKey}
	r, err := messaging.ControlSession{Frames: conn.MessageFrames(netCtx), Store: s, Contact: c.IdentityKey}.Dial(storeCtx)
	return s.run(r), err
}

// openControl reaches c at the first of routes that answers and pins its
// identity on ControlALPN; a route that can't be dialled or doesn't
// complete the handshake gives way to the next, within ctx's budget.
func (h *Hub) openControl(ctx context.Context, c peer.Contact, routes []string) (*firstcontact.Conn, error) {
	var errs []error
	for i, route := range routes {
		routeCtx, cancel := routeBudget(ctx, len(routes)-i)
		conn, err := h.openControlAt(routeCtx, c, route)
		cancel() // the connection outlives it: dial and handshake bound only themselves
		if err == nil {
			return conn, nil
		}
		errs = append(errs, err)
		if ctx.Err() != nil {
			break
		}
	}
	return nil, errors.Join(errs...)
}

// routeBudget bounds one route of left still to try: the last one takes
// what remains of ctx, as a single address always has; an earlier one an
// equal share of it with one share kept for the control exchange, so a
// route that silently drops its connection can't use up the rest.
func routeBudget(ctx context.Context, left int) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	if left <= 1 || !ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, time.Until(deadline)/time.Duration(left+1))
}

func (h *Hub) openControlAt(ctx context.Context, c peer.Contact, route string) (*firstcontact.Conn, error) {
	raw, err := h.pair.cfg.Dial(ctx, route)
	if err != nil {
		return nil, errUnreachable{err}
	}
	return firstcontact.ControlClient(ctx, raw, h.identity, h.pair.cfg.Clock, c.IdentityKey)
}

// controlPins admits a control session from any contact row this side
// retains: active, paused, unpaired or unpaired by the other side.
func (h *Hub) controlPins(fingerprint string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), PairingGrace)
	defer cancel()
	_, err := h.store.PeerMessages().AdmitControl(ctx, fingerprint)
	return err == nil
}

// admitControl binds an inbound control session's store, within the
// contact's bound; the caller holds the contact's claim.
func (h *Hub) admitControl(ctx context.Context, contact string) (messaging.ControlStore, error) {
	h.holdNow(ctx, contact) // a hold its spaces started since the last reconcile goes in this session
	admitted, err := h.store.PeerMessages().AdmitControl(ctx, contact)
	if err != nil {
		return nil, err
	}
	if !h.takeHanded(contact) && !h.takeControl(contact) {
		return nil, errControlTooSoon
	}
	return &noticeStore{ControlStore: admitted, contact: contact}, nil
}

// controlDone records an inbound control session: an attempt only if this
// side's notice went out. One that ended well and carried nothing is a
// knock: it asks for a round, which starts when it has released the contact.
func (h *Hub) controlDone(ctx context.Context, s messaging.ControlStore, r messaging.ControlResult, err error) {
	ns, ok := s.(*noticeStore)
	if !ok {
		return
	}
	run := ns.run(r)
	h.controlEnded(ctx, run, 0)
	if !run.empty() {
		return
	}
	d := h.door(run.contact)
	d.returnControl()
	if err == nil {
		d.oweRound(true)
	}
}

// noticeStore is a control session's store that remembers which of this
// side's notices it offered.
type noticeStore struct {
	messaging.ControlStore
	contact string
	offered int64 // the offered notice's generation, 0 for none
}

// PendingNotice is the store's, remembered.
func (s *noticeStore) PendingNotice(ctx context.Context) (*messaging.ContactState, error) {
	n, err := s.ControlStore.PendingNotice(ctx)
	if n != nil {
		s.offered = int64(n.Gen)
	}
	return n, err
}

func (s *noticeStore) run(r messaging.ControlResult) controlRun {
	return controlRun{contact: s.contact, result: r, offered: s.offered}
}

// controlRun is what one control session with contact did.
type controlRun struct {
	contact string
	result  messaging.ControlResult
	offered int64
}

// notice is the generation the run's attempt counts on: the notice that
// went out, else scheduled.
// empty: neither side had a notice for the other.
func (r controlRun) empty() bool { return r.result == (messaging.ControlResult{}) }

func (r controlRun) notice(scheduled int64) int64 {
	if r.result.Sent {
		return r.offered
	}
	return scheduled
}

// controlEnded records a run's attempt and announces what it stored.
func (h *Hub) controlEnded(ctx context.Context, run controlRun, scheduled int64) {
	if gen := run.notice(scheduled); gen != 0 {
		h.recordNotice(ctx, noticeTry{contact: run.contact, gen: gen, sent: run.result.Sent})
	}
	if run.result.ClosedByUnpair {
		h.dropLive(run.contact)
	}
	if run.result.Received {
		h.PairingChanged()
		h.spacesDue() // the other side unpaired or resumed: a space may connect it again now (#507)
	}
}

// noticeTry is one attempt at the contact's notice of generation gen.
type noticeTry struct {
	contact string
	gen     int64
	sent    bool
}

// recordNotice counts the attempt and schedules the next by the hub's
// backoff.
func (h *Hub) recordNotice(ctx context.Context, t noticeTry) {
	storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), PairingGrace)
	defer cancel()
	root := h.store.PeerMessages()
	n, err := root.Notice(storeCtx, t.contact, t.gen)
	if err != nil {
		h.log.Warn("contact notice unreadable", "err", err)
		return
	}
	outcome := store.NoticeFailed
	if t.sent {
		outcome = store.NoticeSent
	}
	now := h.pair.cfg.Clock()
	if _, err := root.RecordNoticeAttempt(storeCtx, store.NoticeAttempt{Contact: t.contact, Gen: t.gen, Outcome: outcome,
		At: now, Next: now.Add(backoff(n.Attempts + 1))}); err != nil {
		h.log.Warn("contact notice attempt not recorded", "err", err)
	}
}

// refusedAtTLS: a message dial the peer refused at its handshake, as it
// refuses a contact it paused or unpaired.
func refusedAtTLS(err error) bool {
	if err == nil {
		return false
	}
	class := classifySync(err)
	return class == SyncRefused || class == SyncPinMismatch
}

// remotePauses is a bound store that clears the peer's stored pause.
type remotePauses interface {
	ClearRemotePaused(ctx context.Context) error
}

// ClearRemotePause clears the peer's stored pause once a full message
// session of PairingVersion with it succeeded, either role: the peer
// admitted this side, so it is no longer paused.
func ClearRemotePause(ctx context.Context, s messaging.Store, version byte) error {
	clearer, ok := s.(remotePauses)
	if !ok || version < messaging.PairingVersion {
		return nil
	}
	return clearer.ClearRemotePaused(ctx)
}

func (h *Hub) clearRemotePause(ctx context.Context, s messaging.Store, version byte) {
	if err := ClearRemotePause(ctx, s, version); err != nil {
		h.log.Warn("remote pause not cleared", "err", err)
	}
}
