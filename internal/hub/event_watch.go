package hub

import (
	"sync"
	"sync/atomic"

	"github.com/pairtask/pairtask/internal/protocol"
)

// An event watch is a view of the broker's operator events that owns
// nothing (#629). The operator's inbox has one owner at a time, a chat
// session; a watch is for a part of this process that only needs to know
// something changed, such as the Desktop's notifications. It takes no
// session, so it never stands in a chat's way, reads no message and
// confirms none.

// eventWatchBuffer is how many events a watch holds before it is marked
// as having lost some.
const eventWatchBuffer = 64

// EventWatch receives events as they are emitted. When its buffer is
// full the event is dropped and the watch is marked: Lost reports that
// once, and the watcher then looks at everything again.
type EventWatch struct {
	events chan protocol.SessionEvent
	lost   atomic.Bool
}

// Events is the watch's events, in order. It is never closed.
func (w *EventWatch) Events() <-chan protocol.SessionEvent { return w.events }

// Lost: events were dropped, or the hub couldn't describe a change, since
// the last call.
func (w *EventWatch) Lost() bool { return w.lost.Swap(false) }

// offer hands the watch one event without ever blocking the hub.
func (w *EventWatch) offer(ev protocol.SessionEvent) {
	select {
	case w.events <- ev:
	default:
		w.lost.Store(true)
	}
}

// eventWatches is the hub's watches. Events are offered from the Run
// goroutine; watches come and go from any.
type eventWatches struct {
	mu   sync.Mutex
	list []*EventWatch
}

func (e *eventWatches) each(do func(*EventWatch)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, w := range e.list {
		do(w)
	}
}

// WatchEvents starts a watch. It sees events emitted from now on; what
// was true before is for its holder to read.
func (h *Hub) WatchEvents() *EventWatch {
	w := &EventWatch{events: make(chan protocol.SessionEvent, eventWatchBuffer)}
	h.watches.mu.Lock()
	h.watches.list = append(h.watches.list, w)
	h.watches.mu.Unlock()
	return w
}

// UnwatchEvents ends a watch.
func (h *Hub) UnwatchEvents(w *EventWatch) {
	h.watches.mu.Lock()
	defer h.watches.mu.Unlock()
	for i, held := range h.watches.list {
		if held == w {
			h.watches.list = append(h.watches.list[:i], h.watches.list[i+1:]...)
			return
		}
	}
}
