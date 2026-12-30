package hub

import (
	"context"
	"crypto/ed25519"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"

	spacepkg "github.com/pairtask/pairtask/internal/space"
)

// The space reconciler (Pairbook v1) makes this workspace's contacts match
// what the active maps grant: it retires the space-managed contacts that
// no space grants any more, and dials the granted workspaces it isn't paired
// with yet (only those it is the one to dial). It runs after every map
// change or lapse and on a tick, one pass at a time. It never touches a
// manual contact and never dials a workspace the operator refused. It
// shares nothing new: only what was shared over a pairing a space ended
// comes back when the space makes it again (#638).

const (
	reconcileEvery = time.Minute
	dialBackoffMin = 5 * time.Second
	dialBackoffMax = 10 * time.Minute
	dialBudget     = 30 * time.Second
	// notOursWait is how long a target the other side dials is left alone:
	// under reconcileEvery, so each tick asks again.
	notOursWait = reconcileEvery / 2
)

// spaceReconciler runs the passes. A pass only retires and starts dials:
// each dial runs on a worker of its own (at most maxDials, one per
// target), so a slow dial never delays retiring a revoked contact.
type spaceReconciler struct {
	kick   chan struct{}
	cancel context.CancelFunc
	wg     sync.WaitGroup // the loop and every dial worker

	mu      sync.Mutex
	retry   map[string]dialWait // per target: when to dial again
	dialing map[string]bool     // targets with a dial running
	start   int                 // where the next pass starts in the targets, so all get a turn
	full    bool                // a target found every dial slot taken since the last one ended
}

type dialWait struct {
	next time.Time
	wait time.Duration
	stop func() bool // cancels the pass asked for when the wait ends
}

const maxDials = 4

// startSpaceReconciler runs passes until ctx ends or the hub stops it.
func (h *Hub) startSpaceReconciler(ctx context.Context) {
	if h.spaces == nil || h.store == nil {
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	r := &spaceReconciler{kick: make(chan struct{}, 1), cancel: cancel, retry: map[string]dialWait{}, dialing: map[string]bool{}}
	h.reconciler = r
	h.OnSpaceChange(func(string) { r.poke() })
	r.wg.Add(1)
	go r.loop(ctx, h)
	r.poke()
}

// stopSpaceReconciler cancels the passes and dials and waits for them, so
// none outlives Run.
func (h *Hub) stopSpaceReconciler() {
	if r := h.reconciler; r != nil {
		r.cancel()
		r.wg.Wait()
		r.stopRetries()
	}
}

// stopRetries cancels every pass a backoff asked for. One already firing
// only pokes a loop that has ended, which starts nothing.
func (r *spaceReconciler) stopRetries() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, w := range r.retry {
		if w.stop != nil {
			w.stop()
		}
	}
}

func (r *spaceReconciler) poke() {
	select {
	case r.kick <- struct{}{}:
	default:
	}
}

func (r *spaceReconciler) loop(ctx context.Context, h *Hub) {
	defer r.wg.Done()
	tick := time.NewTicker(reconcileEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.kick:
		case <-tick.C:
		}
		if err := r.pass(ctx, h); err != nil {
			h.log.Warn("space reconcile", "err", err)
		}
	}
}

// pass is one reconcile: retire now, then start the dials due.
func (r *spaceReconciler) pass(ctx context.Context, h *Hub) error {
	ep, err := h.PairingEndpoint()
	if err != nil {
		return nil // no identity yet: nothing to reconcile
	}
	self := ep.Identity.Fingerprint()
	if err := h.retireUngranted(ctx, self); err != nil {
		return err
	}
	desired, err := h.desiredPeers(ctx, self)
	if err != nil {
		return err
	}
	h.rearmGranted(ctx, desired)
	for _, target := range r.inTurn(sortedKeys(desired)) {
		r.maybeDial(ctx, h, spaceDialer{h: h, id: ep.Identity, target: target, peer: desired[target]})
	}
	return nil
}

// rearmGranted gives each machine a current map grants its undelivered
// notice again (#607): a pairing a space ended while its Pairbook couldn't
// be reached is told to the peer, which still holds it, so the space can
// pair them anew. The grant stands for the presence a roster can't show;
// the store re-arms one at most once per half hour.
func (h *Hub) rearmGranted(ctx context.Context, desired map[string]grantedPeer) {
	armed := false
	for target := range desired {
		armed = h.rearm(ctx, target) || armed
	}
	if armed {
		h.noticesDue()
	}
}

// inTurn is targets starting one further each pass, so with more targets
// than dial slots, the same first few can't take every slot every time.
func (r *spaceReconciler) inTurn(targets []string) []string {
	if len(targets) == 0 {
		return targets
	}
	r.mu.Lock()
	from := r.start % len(targets)
	r.start++
	r.mu.Unlock()
	return append(slices.Clone(targets[from:]), targets[:from]...)
}

// dials: this workspace is the one of the pair that dials, judged by both
// sides from the same records, the Pairbook's addresses of the two:
//   - of two that host (publish an address), the lower key dials;
//   - one that doesn't host dials one that does, whatever the order,
//     since that side can't reach it;
//   - of two that don't host, the lower key dials through a relay the
//     other listens on: the default case.
//
// Two workspaces neither of which can be dialed don't connect directly.
func (h *Hub) dials(ctx context.Context, self *peer.WorkspaceIdentity, target string, g grantedPeer) bool {
	space := g.spaces[0]
	lower := self.Fingerprint() < target
	if h.dialable(ctx, space, g.key) {
		return lower || !h.dialable(ctx, space, self.PublicKey())
	}
	// Neither hosts (else the one that doesn't would dial the one that does):
	// the lower key dials, through a relay the target listens on.
	return lower && !h.dialable(ctx, space, self.PublicKey()) && h.relayReachable(ctx, space, g.key)
}

// dialable: the Pairbook holds an address of node in space. When it can't
// be told, node counts as dialable: the lower key tries, as before, and a
// higher key waits.
func (h *Hub) dialable(ctx context.Context, space string, node ed25519.PublicKey) bool {
	_, err := h.addressOf(ctx, space, node)
	return !errors.Is(err, spacepkg.ErrNoAddress)
}

// dialingTo: a dial to target is running here, or an attempt is kept.
func (h *Hub) dialingTo(ctx context.Context, target string) bool {
	if r := h.reconciler; r != nil {
		r.mu.Lock()
		running := r.dialing[target]
		r.mu.Unlock()
		if running {
			return true
		}
	}
	return h.store.HasSpaceAttempt(ctx, target)
}

// retireUngranted ends each space-managed contact no active map grants. The
// grant is checked again for each contact under the contacts lock, which
// installs and map activations also take, so neither can slip in between
// the check and the retire.
func (h *Hub) retireUngranted(ctx context.Context, self string) error {
	managed, err := h.store.ManagedSpaceContacts(ctx)
	if err != nil {
		return err
	}
	for w, epoch := range managed {
		retired, err := h.retireIfUngranted(ctx, self, w, epoch)
		if err != nil {
			return err
		}
		if retired {
			h.PairingChanged()
		}
	}
	return nil
}

func (h *Hub) retireIfUngranted(ctx context.Context, self, w string, epoch int64) (bool, error) {
	h.authority.contactsMu.Lock()
	defer h.authority.contactsMu.Unlock()
	desired, err := h.desiredPeers(ctx, self)
	if err != nil {
		return false, err
	}
	if _, granted := desired[w]; granted {
		return h.spaceHold(ctx, w, false)
	}
	kept, err := h.grantedWhenLapsed(ctx, self, w)
	switch {
	case err != nil:
		return false, err
	case kept:
		return h.spaceHold(ctx, w, true)
	}
	retired, err := h.store.RetireSpaceContact(ctx, w, epoch, h.authority.now())
	if retired && err == nil {
		// What was shared over the pairing ends with it, and nothing else on
		// this machine says why (#638).
		h.log.Warn("a team space ended a pairing it made; what was shared over it is off, and comes back by itself only if a space pairs the same machine and person again",
			"contact", protocol.ShortKey(w), "epoch", epoch, "why", "no space that made it grants it now")
	}
	return retired, err
}

// spaceHold starts or ends the spaces' hold on w (#608): a start ends its
// live link, and either change's notice leaves at once.
func (h *Hub) spaceHold(ctx context.Context, w string, held bool) (bool, error) {
	changed, err := h.store.SetSpaceHold(ctx, w, held, h.authority.now())
	if !changed || err != nil {
		return false, err
	}
	if held {
		h.dropLive(w)
	}
	h.noticesDue()
	return true, nil
}

// grantedWhenLapsed: a space whose map lapsed, unrefused, last granted w.
// Its Pairbook couldn't be reached for a while, which is normal for a
// laptop on the move (Siamion, #607): the pairing waits for the space to
// answer again, and only the space's withdrawal, a refusal or leaving it
// ends it.
func (h *Hub) grantedWhenLapsed(ctx context.Context, self, w string) (bool, error) {
	held, err := h.lapsedGrants(ctx, self)
	_, granted := held[w]
	return granted, err
}

// maybeDial starts a worker dialing d's target, unless one runs already,
// too many do, it waits out its backoff, or it is refused or paired.
func (r *spaceReconciler) maybeDial(ctx context.Context, h *Hub, d spaceDialer) {
	if !r.claim(h, d.target) {
		return
	}
	if skip, err := h.skipDial(ctx, d.target); skip || err != nil {
		r.release(h, d.target, nil)
		return
	}
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		dialCtx, cancel := context.WithTimeout(ctx, dialBudget)
		err := errNotOurs
		if h.dials(dialCtx, d.id, d.target, d.peer) { // the directory lookups run here, bounded, after the local checks
			err = d.connect(dialCtx)
		}
		cancel()
		if err != nil && !errors.Is(err, errNotOurs) {
			h.log.Info("space connect failed", "target", d.target, "err", err)
		}
		r.release(h, d.target, err)
		if err == nil {
			h.SyncMessages(d.target) // the new pair connects now, not at the message worker's next tick
		}
	}()
}

// claim marks target as dialing, if it may be dialed now.
func (r *spaceReconciler) claim(h *Hub, target string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if w, waiting := r.retry[target]; waiting && h.authority.now().Before(w.next) {
		return false
	}
	if r.dialing[target] {
		return false
	}
	if len(r.dialing) >= maxDials {
		r.full = true
		return false
	}
	r.dialing[target] = true
	return true
}

// errNotOurs: the other side of the pair is the one that dials.
var errNotOurs = errors.New("hub: the other workspace dials")

// release ends target's dial: a failure doubles its wait, within bounds,
// and asks for a pass when the wait ends, so the retry doesn't sit until
// the next tick or change (#507). One that found no free slot is dialed
// now, not at the next tick (#797).
func (r *spaceReconciler) release(h *Hub, target string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.dialing, target)
	if r.full {
		r.full = false
		r.poke()
	}
	w := r.retry[target]
	if w.stop != nil {
		w.stop()
	}
	switch {
	case err == nil:
		delete(r.retry, target)
		return
	case errors.Is(err, errNotOurs):
		r.retry[target] = dialWait{next: h.authority.now().Add(notOursWait)}
		return
	}
	w.wait = min(max(2*w.wait, dialBackoffMin), dialBackoffMax)
	w.next = h.authority.now().Add(w.wait)
	w.stop = h.authority.after(w.wait, r.poke)
	r.retry[target] = w
}

// skipDial: the operator refused target, or it is a contact already.
func (h *Hub) skipDial(ctx context.Context, target string) (bool, error) {
	refused, err := h.store.SpaceRefused(ctx, target)
	if err != nil || refused {
		return true, err // the operator's refusal comes first, always
	}
	paired, err := h.paired(ctx, target)
	if err != nil || !paired {
		return paired, err
	}
	if !h.store.HasSpaceAttempt(ctx, target) {
		return true, nil
	}
	// Finish a crossed space attempt only while the current contact is
	// space-managed. A direct link established meanwhile is protected.
	managed, err := h.store.SpaceManagedContact(ctx, target)
	return !managed, err
}

// paired: a current pairing or a locally held direct pairing holds the
// contact's place. Only a peer-ended space-managed link can be taken over
// by the reconciler without a local operator decision.
func (h *Hub) paired(ctx context.Context, key string) (bool, error) {
	if _, found, err := h.store.Contact(ctx, key); err != nil || !found {
		return false, err
	}
	ended, err := h.store.EndedByPeer(ctx, key)
	if err != nil {
		return false, err
	}
	if ended {
		managed, err := h.store.SpaceManagedContact(ctx, key)
		return !managed, err
	}
	return h.store.PeerMessages().Confirmed(ctx, key)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
