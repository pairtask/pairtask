package hub

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pairtask/pairtask/internal/space"
)

// The default readers (#497): the apps reading this machine's own inbox
// that have a session attached now. A Desktop's owner knows them and hands
// them to the hub, which publishes them to every space apart from the
// shared agents, never as one. Being listed grants nothing: it says only
// who reads this machine's messages.

// readersSettle coalesces reader changes into one publish.
const readersSettle = time.Second

type readerSource struct {
	list      atomic.Pointer[func() []space.Reader]
	pending   atomic.Bool
	slots     sync.Map // space ID → *sync.Mutex: one agents publish per space at a time
	published sync.Map // space ID → time.Time of its last agents publish that landed
}

// agentsRepublish is how often a space is sent its agents again with no
// change: a Pairbook shows a member only lists fresher than a day
// (agentsFresh there), so a quiet machine would read "lists no agents"
// (the home Mac's audit, 2026-12-04).
const agentsRepublish = 12 * time.Hour

// agentsDue: space's agents haven't landed within agentsRepublish.
func (r *readerSource) agentsDue(spaceID string, now time.Time) bool {
	last, ok := r.published.Load(spaceID)
	return !ok || now.Sub(last.(time.Time)) >= agentsRepublish
}

// publishSlot holds space's publish slot until the returned func is
// called: publishes to one space land in order, and a slow Pairbook delays
// only its own space's.
func (r *readerSource) publishSlot(spaceID string) (release func()) {
	m, _ := r.slots.LoadOrStore(spaceID, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// SetDefaultReaders sets where the hub reads the default readers from; nil
// lists none. Safe from any goroutine.
func (h *Hub) SetDefaultReaders(list func() []space.Reader) {
	if list == nil {
		h.readers.list.Store(nil)
		return
	}
	h.readers.list.Store(&list)
}

// DefaultReadersChanged republishes every bound space's agents, once for
// every burst of changes within readersSettle.
func (h *Hub) DefaultReadersChanged() {
	if !h.readers.pending.CompareAndSwap(false, true) {
		return
	}
	time.AfterFunc(readersSettle, func() {
		h.readers.pending.Store(false)
		h.publishAllAgents(context.Background())
	})
}

func (h *Hub) defaultReaders() []space.Reader {
	if list := h.readers.list.Load(); list != nil {
		return (*list)()
	}
	return nil
}
