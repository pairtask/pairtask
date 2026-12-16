package hub

import (
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// A round may run on a live link. Only the hub loop may advance the
// event revision, even when a contact notification already owns the wake.
func TestRoomRoundDefersEmissionToHub(t *testing.T) {
	var h Hub
	h.pair.changed = make(chan struct{}, 1)
	h.msgs.init(h.pair.changed)
	w := h.WatchEvents()
	defer h.UnwatchEvents(w)
	h.MessagesChanged("home")
	for range 2 {
		h.afterRoomRound("home", messaging.Result{RoomMembersKept: 1})
	}
	if h.revision != 0 {
		t.Fatalf("link advanced revision to %d before hub ran", h.revision)
	}
	select {
	case <-h.pair.changed:
	default:
		t.Fatal("missing wake")
	}
	h.announceBackground()
	h.announceBackground()
	if h.revision != 2 {
		t.Fatalf("want two coalesced events, got %d", h.revision)
	}
	seen := map[string]bool{}
	for range 2 {
		select {
		case e := <-w.Events():
			seen[string(e.Kind)] = true
		default:
			t.Fatal("missing event")
		}
	}
	if !seen[protocol.EventRoomsChanged] || !seen[protocol.EventContactMessagesChanged] {
		t.Fatalf("got events %v", seen)
	}
	h.afterRoomRound("home", messaging.Result{RoomMembersKept: 1})
	select {
	case <-h.pair.changed:
	default:
		t.Fatal("missing room-only wake")
	}
	h.announceBackground()
	if h.revision != 3 {
		t.Fatalf("room-only change lost: revision %d", h.revision)
	}
}
