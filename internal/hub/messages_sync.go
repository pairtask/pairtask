package hub

import (
	"context"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/peer/firstcontact"
	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// startMessageWorker syncs the contacts this side dials, up to
// messageSyncs sessions at once and one per contact: at start, when woken,
// and when a contact's next sync is due. It also collects the message store
// hourly.
func (h *Hub) startMessageWorker(ctx context.Context) {
	h.msgs.init()
	tick := h.pair.cfg.MessageTick
	var ticker *time.Ticker
	if tick == nil {
		ticker = time.NewTicker(MessageActiveInterval)
		tick = ticker.C
	}
	if !h.pair.workers.Go(func() {
		if ticker != nil {
			defer ticker.Stop()
		}
		h.messageLoop(ctx, tick)
	}) {
		stopTicker(ticker) // shutdown began: no worker
	}
}

// messageSyncs bounds the sessions the worker runs at once; the loop never
// waits on one, and a contact that finds no slot waits in line (syncPool).
const messageSyncs = 4

func (h *Hub) messageLoop(ctx context.Context, tick <-chan time.Time) {
	var collected time.Time
	watch := recoveryWatch{lastTick: h.contactNow()}
	pool := newSyncPool()
	pool.posted = func() []syncJob { return h.askedJobs(ctx) }
	pool.left = func(asked, ranked int) {
		h.places.line.Store(int32(asked))
		h.places.unsent.Store(int32(ranked))
	}
	pool.rank = func(j syncJob) int { return h.callRank(ctx, j.contact) }
	pool.pass = func() func(syncJob) bool { return h.newCallPass(ctx).may }
	pool.finish = h.places.ended
	defer pool.wg.Wait()
	h.syncDue(ctx, pool, true)
	h.noticePass(ctx, pool) // notices left from before a restart
	for {
		pool.fill() // the one place that starts sessions, after everything is in line
		select {
		case <-ctx.Done():
			return
		case <-pool.freed:
		case <-h.msgs.requests.wake:
		case <-h.msgs.notices:
			h.noticePass(ctx, pool)
		case <-tick:
			watch.tick(h)
			h.syncDue(ctx, pool, false)
			h.noticePass(ctx, pool)
			h.roomCopiesDue() // a full outbox may have room now (#622)
			collected = h.collectMessages(ctx, collected)
		}
	}
}

// syncJob is a session with contact.
func (h *Hub) syncJob(ctx context.Context, contact string) syncJob {
	return syncJob{key: "sync " + contact, contact: contact, run: func() {
		h.syncContact(ctx, contact)
	}}
}

// askedJobs are the sessions asked for since the last call.
func (h *Hub) askedJobs(ctx context.Context) []syncJob {
	var jobs []syncJob
	for _, contact := range h.msgs.requests.take() {
		jobs = append(jobs, h.syncJob(ctx, contact))
	}
	for _, contact := range h.msgs.requests.takeNotices() {
		jobs = append(jobs, h.noticeJob(ctx, contact))
	}
	return jobs
}

// dueSyncJob is a session with a contact whose time has come, if it still
// has when its turn comes: another session may have settled it meanwhile.
func (h *Hub) dueSyncJob(ctx context.Context, contact string) syncJob {
	j := h.syncJob(ctx, contact)
	run := j.run
	j.run = func() {
		if h.syncIsDue(contact, h.pair.cfg.Clock()) {
			run()
		}
	}
	return j
}

func (h *Hub) syncIsDue(contact string, now time.Time) bool {
	return !now.Before(h.MessageSyncStatus(contact).NextAt)
}

// markDue makes a contact due on the next tick.
func (h *Hub) markDue(contact string) {
	w := &h.msgs
	w.mu.Lock()
	defer w.mu.Unlock()
	if s := w.syncs[contact]; s != nil {
		s.NextAt = time.Time{}
	}
}

// syncDue starts a session with every contact whose next sync is due, or
// with all of them.
func (h *Hub) syncDue(ctx context.Context, pool *syncPool, all bool) {
	contacts, err := h.store.Contacts(ctx)
	if err != nil {
		h.log.Warn("message sync: contacts unreadable", "err", err)
		return
	}
	now := h.pair.cfg.Clock()
	for _, c := range contacts {
		if all || h.syncIsDue(c.IdentityKey, now) {
			pool.add(h.dueSyncJob(ctx, c.IdentityKey))
		}
	}
}

func (h *Hub) collectMessages(ctx context.Context, last time.Time) time.Time {
	now := h.pair.cfg.Clock()
	if now.Sub(last) < messageCollectEvery {
		return last
	}
	if err := h.store.PeerMessages().Collect(ctx, now); err != nil {
		h.log.Warn("message collect failed", "err", err)
		return last
	}
	h.consentDue() // it may have expired held requests (#293)
	return now
}

// syncContact runs one session with a confirmed contact this side dials,
// and schedules the next. The side that never dials the contact knocks.
func (h *Hub) syncContact(ctx context.Context, contact string) {
	c, token, ok := h.dialedContact(ctx, contact)
	if !ok {
		h.door(contact).knock(ctx)
		return
	}
	requested := h.asked.has(contact)
	end, free := h.door(contact).beginRound()
	if !free {
		return // a session with this contact is running already; the round follows it
	}
	result, live, err := h.dialSession(ctx, c)
	if refusedAtTLS(err) {
		h.controlDial(ctx, c, []string{c.Destination}, 0) // D9: the peer may hold no address for this side (#276)
	}
	end(result.Moved())
	h.afterRoomRound(contact, result)
	h.ConsentConflicts(contact, result.ConsentConflicts)
	h.RoundOver(contact, result)
	if err != nil {
		h.logSession("message sync failed", contact, err)
		h.syncFailed(ctx, c, failedWith(token, err), h.wantsAnother(ctx, contact, requested) && h.door(contact).triesSoon(ctx, err))
		return
	}
	if !h.recordDial(contact, syncOutcome{token: token, active: h.messagesWaiting(ctx, contact)}) {
		h.dropLink(live) // the contact moved since it started
		return
	}
	if live != nil {
		live.link.token = token
		h.goLive(ctx, live)
	}
}

// wantsAnother: a failed session with contact was asked for, or was a poll
// that found messages waiting from a try that failed before.
func (h *Hub) wantsAnother(ctx context.Context, contact string, requested bool) bool {
	return requested || h.outbox(contact, 0).messagesWaiting(ctx)
}

// syncFailed records a failed session with c. A link that dropped is
// redialed soon; so is a round that had no chance now.
func (h *Hub) syncFailed(ctx context.Context, c peer.Contact, failure syncOutcome, soon bool) {
	if !h.recordDial(c.IdentityKey, failure) || h.retryLive(ctx, c.IdentityKey) {
		return
	}
	if soon {
		d := h.door(c.IdentityKey)
		d.pollEarlier(ctx, failure)
		d.retryCapacity(ctx, c, false)
	}
}

// retryLive redials soon a contact whose link dropped and whose redial
// failed. It reports whether the link's redial policy applies.
func (h *Hub) retryLive(ctx context.Context, contact string) bool {
	w := &h.live
	w.mu.Lock()
	w.ready()
	linked := w.failures[contact] > 0
	w.mu.Unlock()
	if linked && ctx.Err() == nil {
		h.scheduleRedial(contact)
	}
	return linked
}

// dialedContact is the contact when it is confirmed and this side dials
// it, and the token its dial records under.
func (h *Hub) dialedContact(ctx context.Context, contact string) (peer.Contact, dialToken, bool) {
	if !h.canDial() || h.Live(contact) {
		return peer.Contact{}, dialToken{}, false
	}
	if !h.messagePins(contact) {
		return peer.Contact{}, dialToken{}, false
	}
	c, found, err := h.store.Contact(ctx, contact)
	if err != nil || !found {
		return peer.Contact{}, dialToken{}, false
	}
	if !dials(c, h.identity.Fingerprint()) {
		return peer.Contact{}, dialToken{}, false
	}
	token, current := h.markDialed(c)
	return c, token, current
}

// canDial: an identity to present, a way to reach a destination, and not
// paused (#492).
func (h *Hub) canDial() bool {
	return h.identity != nil && h.pair.cfg.Dial != nil && !h.paused.Load()
}

// dialSession reaches the contact, pins its identity and runs the dialing
// side of a first round. The network is bounded by MessageBudget; the store
// is given PairingGrace beyond it, so a received message settles. When both
// sides speak LiveVersion and have a slot, the connection stays open: the
// caller keeps the returned link.
func (h *Hub) dialSession(ctx context.Context, c peer.Contact) (messaging.Result, *dialedLink, error) {
	netCtx, cancelNet := context.WithTimeout(ctx, MessageBudget)
	defer cancelNet()
	storeCtx, cancelStore := context.WithTimeout(context.WithoutCancel(ctx), MessageBudget+PairingGrace)
	defer cancelStore()
	admitted, err := h.admit(storeCtx, c.IdentityKey)
	if err != nil {
		return messaging.Result{}, nil, err
	}
	conn, err := h.openMessages(netCtx, c)
	if err != nil {
		return messaging.Result{}, nil, err
	}
	h.NoteWorkspaceKey(storeCtx, conn.PeerKey())
	counted := &messaging.Counted{Frames: conn.MessageFrames(netCtx)}
	s := messaging.Session{Frames: counted, Store: admitted, Contact: c.IdentityKey, Now: h.pair.cfg.Clock}
	r, version, err := s.OpenDial(storeCtx)
	h.SessionVersionSeen(admitted)
	if err == nil {
		h.clearRemotePause(storeCtx, admitted, version)
	}
	if err != nil || version < messaging.LiveVersion {
		conn.Close()
		return r, nil, err
	}
	d, err := h.stayOpen(s, conn, h.offerLink(c.IdentityKey, r))
	if d != nil {
		d.first = FirstRound{Carried: counted, Version: version, Store: admitted}
	}
	return r, d, err
}

// openMessages dials the contact and pins its identity; a hub paused
// meanwhile closes the connection (#492).
func (h *Hub) openMessages(ctx context.Context, c peer.Contact) (*firstcontact.Conn, error) {
	raw, err := h.pair.cfg.Dial(ctx, c.Destination)
	if err != nil {
		return nil, errUnreachable{err}
	}
	conn, err := firstcontact.MessageClient(ctx, raw, h.identity, h.pair.cfg.Clock, c.IdentityKey)
	if err != nil {
		return nil, err
	}
	if h.paused.Load() {
		conn.Close()
		return nil, errPaused
	}
	return conn, nil
}

// stayOpen agrees with the peer whether the connection stays open as a live
// link, and closes it otherwise.
func (h *Hub) stayOpen(s messaging.Session, conn *firstcontact.Conn, offer *linkOffer) (*dialedLink, error) {
	on, err := s.OfferLive(offer.stands())
	if err != nil || !on {
		offer.withdraw()
		conn.Close()
		return nil, err
	}
	link := offer.accepted()
	if link == nil {
		conn.Close()
		return nil, nil
	}
	return &dialedLink{conn: conn, link: link}, nil
}

// errUnreachable is a dial that never reached the contact.
type errUnreachable struct{ err error }

func (e errUnreachable) Error() string { return "contact unreachable: " + e.err.Error() }
func (e errUnreachable) Unwrap() error { return e.err }

// messagesWaiting: anything still to send or confirm, or recent traffic.
func (h *Hub) messagesWaiting(ctx context.Context, contact string) bool {
	if h.outbox(contact, 0).waiting(ctx) {
		return true
	}
	h.msgs.mu.Lock()
	defer h.msgs.mu.Unlock()
	return h.pair.cfg.Clock().Sub(h.msgs.traffic[contact]) < messageRecent
}

// markDialed takes the contact's destination and marks a dial of it; a
// read older than the destination already dialled dials nothing.
func (h *Hub) markDialed(c peer.Contact) (dialToken, bool) {
	token, current, moved := h.adoptDial(c)
	if moved {
		h.leaveAddress(c, false) // this dial is the redial
	}
	return token, current
}

func (h *Hub) adoptDial(c peer.Contact) (token dialToken, current, moved bool) {
	w := &h.msgs
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.syncOf(c.IdentityKey)
	if current, moved = s.adopt(c); !current {
		return dialToken{}, false, false
	}
	s.Dials, s.LastAttempt = true, h.pair.cfg.Clock()
	return dialToken{s.gen, w.epoch}, true, moved
}

// recordSync records a session's outcome and when to sync next.
func (h *Hub) recordSync(contact, failure string, active bool) {
	w := &h.msgs
	w.mu.Lock()
	defer w.mu.Unlock()
	h.recordOn(w.syncOf(contact), failure, active)
}

// recordOn records an outcome into s; the caller holds h.msgs.mu.
func (h *Hub) recordOn(s *MessageSync, failure string, active bool) {
	now := h.pair.cfg.Clock()
	s.LastFailure, s.RelayRefusal = failure, ""
	switch {
	case failure != "":
		if s.Failures == 0 {
			s.FailingSince = now
		}
		s.Failures++
		s.NextAt = now.Add(backoff(s.Failures))
	case active:
		s.Failures, s.LastSuccess, s.NextAt, s.FailingSince = 0, now, now.Add(MessageActiveInterval), time.Time{}
	default:
		s.Failures, s.LastSuccess, s.NextAt, s.FailingSince = 0, now, now.Add(MessageIdleInterval), time.Time{}
	}
}
