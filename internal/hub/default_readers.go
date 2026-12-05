package hub

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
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
	list    atomic.Pointer[func() []space.Reader]
	pending atomic.Bool
	slots   sync.Map // space ID → *sync.Mutex: one agents publish per space at a time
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
		// Contacts first: waking them is quick, while a slow Pairbook can
		// hold the space publishes (codex-1).
		h.syncAllContacts(context.Background())
		h.publishAllAgents(context.Background())
	})
}

// ownPresence is what this node tells its contacts (#497): a Desktop (its
// owner sets the readers source) with the apps reading its inbox now, or
// a broker, which has none.
func (h *Hub) ownPresence() messaging.Presence {
	if h.readers.list.Load() == nil {
		return messaging.Presence{Kind: messaging.KindBroker}
	}
	p := messaging.Presence{Kind: messaging.KindDesktop}
	for _, r := range h.defaultReaders() {
		if r.State == "connected" {
			p.Readers = append(p.Readers, r.Name)
		}
	}
	return p
}

// syncAllContacts starts a session with every contact, so each hears the
// readers now rather than at its next scheduled sync.
func (h *Hub) syncAllContacts(ctx context.Context) {
	contacts, err := h.store.Contacts(ctx)
	if err != nil {
		h.log.Warn("presence: contacts unreadable", "err", err)
		return
	}
	for _, c := range contacts {
		h.SyncMessages(c.IdentityKey)
	}
}

func (h *Hub) defaultReaders() []space.Reader {
	if list := h.readers.list.Load(); list != nil {
		return (*list)()
	}
	return nil
}
