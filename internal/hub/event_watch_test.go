package hub

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A watch sees events with no operator session open, and opening one
// beside it is not refused: a watch owns nothing.
func TestEventWatchSeesEventsAndOwnsNothing(t *testing.T) {
	h := newTestHub(t)
	w := h.WatchEvents()
	h.emit(protocol.SessionEvent{Kind: protocol.EventContactMessagesChanged, ContactKey: "sha256:aa"})
	select {
	case ev := <-w.Events():
		if ev.Kind != protocol.EventContactMessagesChanged || ev.ContactKey != "sha256:aa" {
			t.Fatalf("event %+v", ev)
		}
	default:
		t.Fatal("the watch got no event")
	}
	if h.owner != nil {
		t.Fatal("a watch took the inbox")
	}
	if w.Lost() {
		t.Fatal("lost with room in the buffer")
	}
}

// A full watch never blocks the hub: the event is dropped and the watch
// says so once.
func TestEventWatchMarksWhatItDropped(t *testing.T) {
	h := newTestHub(t)
	w := h.WatchEvents()
	for range eventWatchBuffer + 1 {
		h.emit(protocol.SessionEvent{Kind: protocol.EventRoomsChanged})
	}
	if !w.Lost() {
		t.Fatal("an overflow wasn't marked")
	}
	if w.Lost() {
		t.Fatal("lost is reported twice")
	}
}

// A change the hub couldn't describe marks every watch, and an ended
// watch gets nothing more.
func TestEventWatchResyncAndEnd(t *testing.T) {
	h := newTestHub(t)
	kept, ended := h.WatchEvents(), h.WatchEvents()
	h.UnwatchEvents(ended)
	h.forceResync()
	h.emit(protocol.SessionEvent{Kind: protocol.EventRoomsChanged})
	if !kept.Lost() {
		t.Fatal("a forced resync didn't mark the watch")
	}
	if ended.Lost() || len(ended.Events()) != 0 {
		t.Fatal("an ended watch was still told")
	}
}
