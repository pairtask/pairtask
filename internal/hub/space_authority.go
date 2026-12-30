package hub

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
)

// Space authority (Pairbook v1): the map each pinned space currently runs
// on. A map becomes active only after the store kept it (its mark already
// durable), and stops being active at its ExpiresAt, by a timer of its own:
// a transient refresh failure never moves that timer. An explicit directory
// refusal suspends the map without forgetting its durable mark. Whoever acts
// on a space's map (the reconciler) is told after every change, outside
// any lock.

// SpaceTiming is the clock and timers space authority runs on; tests
// replace them.
type SpaceTiming struct {
	Now   func() time.Time
	After func(d time.Duration, f func()) (stop func() bool)
}

func realSpaceTiming() SpaceTiming {
	return SpaceTiming{Now: time.Now, After: func(d time.Duration, f func()) func() bool { return time.AfterFunc(d, f).Stop }}
}

// spaceKey is a space's ID inside the authority.
type spaceKey string

// spaceAuthority holds the active maps; safe from any goroutine.
type spaceAuthority struct {
	mu         sync.Mutex
	timing     SpaceTiming
	active     map[spaceKey]activeMap
	gen        uint64
	writing    map[spaceKey]*sync.Mutex // one map write or unpin per space at a time
	refreshing map[spaceKey]*sync.Mutex // one directory read per space; older responses cannot race newer ones
	// contactsMu orders installs, retires and map changes: taken after a
	// space lock, never before one, and never while calling listeners.
	contactsMu sync.Mutex
	refused    map[spaceKey]string      // why the last refresh failed, for status
	rereads    map[spaceKey]func() bool // stops the timer that reads a map dated ahead again
	forbidden  map[spaceKey]bool        // explicit directory refusal suspended the map
	hosted     hostedGroups             // the groups this workspace hosts a room for (#628)
	notify     []func(space string)
	closed     bool       // Run ended: no timer, no activation, no callback
	calls      int        // listener calls running now
	drained    *sync.Cond // signalled when calls drops to 0; on mu
}

type activeMap struct {
	v    pairbook.VerifiedMap
	gen  uint64
	stop func() bool
}

func newSpaceAuthority() *spaceAuthority {
	a := &spaceAuthority{timing: realSpaceTiming(), active: map[spaceKey]activeMap{}, writing: map[spaceKey]*sync.Mutex{}, refreshing: map[spaceKey]*sync.Mutex{}, refused: map[spaceKey]string{}, rereads: map[spaceKey]func() bool{}, forbidden: map[spaceKey]bool{}}
	a.drained = sync.NewCond(&a.mu)
	return a
}

// SetSpaceTiming replaces the clock and timers; call it before Run.
func (h *Hub) SetSpaceTiming(t SpaceTiming) {
	h.authority.mu.Lock()
	h.authority.timing = t
	h.authority.mu.Unlock()
}

// OnSpaceChange registers f, called with a space's ID after its active map
// changes or lapses.
func (h *Hub) OnSpaceChange(f func(space string)) {
	h.authority.mu.Lock()
	h.authority.notify = append(h.authority.notify, f)
	h.authority.mu.Unlock()
}

// KeepSpaceMap keeps m as space's map (verified against the pin and the
// stored mark, durable first) and makes it the active one.
// Listeners are told after every lock is released, so one may refresh the
// same space; they read the current state rather than trust the call.
func (h *Hub) KeepSpaceMap(ctx context.Context, space string, m pairbook.SignedSpaceMap) error {
	notify, err := h.keepSpaceMap(ctx, space, m, nil)
	h.authority.tell(notify, spaceKey(space))
	return err
}

// keepSpaceMap may pin the result to the directory request's exact pin,
// so a response after an intervening leave/rejoin cannot activate it.
func (h *Hub) keepSpaceMap(ctx context.Context, id string, m pairbook.SignedSpaceMap, expected *space.Pin) ([]func(string), error) {
	if h.store == nil {
		return nil, errNoSpaceStore
	}
	a, k := h.authority, spaceKey(id)
	unlock := a.lockSpace(k)
	defer unlock()
	if err := h.checkRefreshPin(ctx, id, expected); err != nil {
		return nil, err
	}
	v, err := h.store.KeepSpaceMap(ctx, id, m, a.now())
	if err != nil {
		return nil, err
	}
	a.contactsMu.Lock()
	defer a.contactsMu.Unlock()
	return a.activate(k, v), nil
}

func (h *Hub) checkRefreshPin(ctx context.Context, id string, expected *space.Pin) error {
	if expected == nil {
		return nil
	}
	held, found, err := h.store.SpacePin(ctx, id)
	if err != nil {
		return err
	}
	if !found || !held.Equal(*expected) {
		return errSpacePinMoved
	}
	return nil
}

// suspendSpaceMap ends the refused space's authority, but retains its pin
// and mark. It cannot suspend a newer map or a different pin.
func (h *Hub) suspendSpaceMap(ctx context.Context, pin space.Pin, mark pairbook.Mark) ([]func(string), error) {
	a, k := h.authority, spaceKey(pin.Space)
	unlock := a.lockSpace(k)
	applied, err := h.store.SuspendSpaceMap(ctx, pin, mark)
	var notify []func(string)
	if applied && err == nil {
		a.contactsMu.Lock()
		notify = a.suspend(k)
		a.contactsMu.Unlock()
	}
	unlock()
	return notify, err
}

// unpinSpace removes space's pin and map and ends its authority, under the
// space's writer lock, so a refresh in flight can't bring it back.
func (h *Hub) unpinSpace(ctx context.Context, k spaceKey) error {
	a := h.authority
	unlock := a.lockSpace(k)
	err := h.store.UnpinSpace(ctx, string(k))
	var notify []func(string)
	if err == nil {
		a.contactsMu.Lock()
		notify = a.forget(k)
		a.contactsMu.Unlock()
	}
	unlock()
	h.authority.tell(notify, k)
	return err
}

var errSpacePinMoved = errors.New("hub: the space pin changed during refresh")

// errNoSpaceStore: a hub without a store keeps no space maps.
var errNoSpaceStore = errors.New("hub: no store for space maps")

// SpaceAuthority is space's active map, if it has one that hasn't expired.
func (h *Hub) SpaceAuthority(space string) (pairbook.VerifiedMap, bool) {
	return h.authority.get(spaceKey(space))
}

// restoreSpaceMaps makes each unsuspended kept map active again, if it
// still verifies against its pin and its own mark now.
func (h *Hub) restoreSpaceMaps(ctx context.Context) {
	if h.store == nil {
		return // a hub run without a store keeps no spaces
	}
	if err := h.loadHostedGroups(ctx); err != nil { // #628
		h.log.Warn("hosted group rooms not loaded", "err", err)
	}
	pins, err := h.store.SpacePins(ctx)
	if err != nil {
		h.log.Warn("space maps not restored", "err", err)
		return
	}
	for _, pin := range pins {
		h.restoreSpaceMap(ctx, spaceKey(pin.Space))
	}
}

func (h *Hub) restoreSpaceMap(ctx context.Context, k spaceKey) {
	suspended, err := h.store.SpaceMapSuspended(ctx, string(k))
	if err != nil {
		h.log.Warn("space suspension not read", "space", string(k), "err", err)
		return
	}
	if suspended {
		h.authority.tell(h.authority.suspend(k), k)
		return
	}
	m, _, found, err := h.store.SpaceMap(ctx, string(k))
	if err != nil || !found {
		return
	}
	if err := h.KeepSpaceMap(ctx, string(k), m); err != nil && !errors.Is(err, pairbook.ErrExpired) {
		h.log.Warn("space map not restored", "space", string(k), "err", err)
	}
}

func (a *spaceAuthority) now() time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.timing.Now()
}

// after runs f once d has passed, by the authority's timing.
func (a *spaceAuthority) after(d time.Duration, f func()) (stop func() bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.timing.After(d, f)
}

// lockSpace serializes map writes, installs and unpin of one space.
func (a *spaceAuthority) lockSpace(k spaceKey) func() {
	return a.lockKey(a.writing, k)
}

func (a *spaceAuthority) lockRefresh(k spaceKey) func() {
	return a.lockKey(a.refreshing, k)
}

func (a *spaceAuthority) lockKey(locks map[spaceKey]*sync.Mutex, k spaceKey) func() {
	a.mu.Lock()
	l, ok := locks[k]
	if !ok {
		l = &sync.Mutex{}
		locks[k] = l
	}
	a.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// activate makes v space's active map, with a timer for its expiry, and
// is who to tell (none for the same map again, or after close).
func (a *spaceAuthority) activate(k spaceKey, v pairbook.VerifiedMap) []func(string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return nil
	}
	delete(a.forbidden, k)
	if old, ok := a.active[k]; ok && old.v.Mark == v.Mark {
		return nil
	}
	a.replace(k, v)
	return a.listeners()
}

// replace swaps in v and its timer; a.mu held.
func (a *spaceAuthority) replace(k spaceKey, v pairbook.VerifiedMap) {
	if old, ok := a.active[k]; ok {
		old.stop()
	}
	a.gen++
	gen := a.gen
	wait := time.UnixMilli(v.ExpiresAt).Sub(a.timing.Now())
	stop := a.timing.After(wait, func() { a.lapse(k, gen) })
	a.active[k] = activeMap{v: v, gen: gen, stop: stop}
}

// lapse ends space's map gen, unless a newer one replaced it.
func (a *spaceAuthority) lapse(k spaceKey, gen uint64) {
	a.mu.Lock()
	if !a.holds(k, gen) {
		a.mu.Unlock()
		return
	}
	delete(a.active, k)
	notify := a.listeners()
	a.mu.Unlock()
	a.tell(notify, k)
}

// holds: k's active map is still generation gen, and authority is open;
// a.mu held.
func (a *spaceAuthority) holds(k spaceKey, gen uint64) bool {
	cur, ok := a.active[k]
	return ok && !a.closed && cur.gen == gen
}

func (a *spaceAuthority) get(k spaceKey) (pairbook.VerifiedMap, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cur, ok := a.active[k]
	if !ok || pairbook.Millis(a.timing.Now()) >= cur.v.ExpiresAt {
		return pairbook.VerifiedMap{}, false
	}
	return cur.v, true
}

// suspend records the directory refusal and stops any active map.
func (a *spaceAuthority) suspend(k spaceKey) []func(string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return nil
	}
	already := a.forbidden[k]
	a.forbidden[k] = true
	if cur, ok := a.active[k]; ok {
		cur.stop()
		delete(a.active, k)
		return a.listeners()
	}
	if !already {
		return a.listeners()
	}
	return nil
}

// forget drops space's active map (on unpin), and is who to tell.
func (a *spaceAuthority) forget(k spaceKey) []func(string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.forbidden, k)
	delete(a.refused, k)
	a.stopReread(k)
	cur, ok := a.active[k]
	if !ok || a.closed {
		return nil
	}
	cur.stop()
	delete(a.active, k)
	return a.listeners()
}

// close stops every timer and every later activation and callback, then
// waits for listener calls still running: Run has ended.
func (a *spaceAuthority) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed = true
	for space, cur := range a.active {
		cur.stop()
		delete(a.active, space)
	}
	for space := range a.rereads {
		a.stopReread(space)
	}
	for a.calls > 0 {
		a.drained.Wait()
	}
}

func (a *spaceAuthority) listeners() []func(string) {
	return slices.Clone(a.notify)
}

// tell calls each listener in turn, outside every lock. Once authority is
// closed no further listener starts, and close waits for any that is
// running, so none runs after Run has ended.
func (a *spaceAuthority) tell(fs []func(string), k spaceKey) {
	for _, f := range fs {
		if !a.beginCall() {
			return
		}
		f(string(k))
		a.endCall()
	}
}

func (a *spaceAuthority) beginCall() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return false
	}
	a.calls++
	return true
}

func (a *spaceAuthority) endCall() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls--
	if a.calls == 0 {
		a.drained.Broadcast()
	}
}
