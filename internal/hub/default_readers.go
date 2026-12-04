package hub

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/pairtask/pairtask/internal/space"
)

// The default readers (#497): the apps reading this machine's own inbox
// that have a session attached now. A Desktop's owner knows them and hands
// them to the hub, which lists them in every space it publishes agents to,
// beside the shared agents. Being listed grants nothing: it says only who
// reads this machine's messages.

// readersSettle coalesces reader changes into one publish.
const readersSettle = time.Second

type readerSource struct {
	list    atomic.Pointer[func() []space.Agent]
	pending atomic.Bool
}

// SetDefaultReaders sets where the hub reads the default readers from; nil
// lists none. Safe from any goroutine.
func (h *Hub) SetDefaultReaders(list func() []space.Agent) {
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

func (h *Hub) defaultReaders() []space.Agent {
	if list := h.readers.list.Load(); list != nil {
		return (*list)()
	}
	return nil
}
