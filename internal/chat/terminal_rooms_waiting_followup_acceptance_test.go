package chat

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestHostedRoomMarksTheMatchingVisibleTag(t *testing.T) {
	r := tagsIn("studio", 1, "codex")
	r.Contact, r.ThroughID, r.Through = homeKey, "current-tag", 514
	m := waitingFor(r)
	m.selectView(m.hostedTab(homeKey, "studio"))
	thread := m.contacts.thread(homeKey)
	for _, v := range []protocol.ContactMessageView{
		{ID: "current-tag", Cursor: 1, Seq: 4000, Direction: "in", Room: "studio", PairingEpoch: 2},
		{ID: "earlier-post", Cursor: 2, Seq: 9000, Direction: "in", Room: "studio", PairingEpoch: 3},
	} {
		thread.rows[rowKey(v)] = v
	}
	if msg, ok := m.seenNow(); ok {
		t.Fatalf("reported a tag before its current pairing row was visible: %+v", msg)
	}
	visible := protocol.ContactMessageView{
		ID: "current-tag", Cursor: 3, Seq: 9001, Direction: "in", Room: "studio", PairingEpoch: 3,
	}
	thread.rows[rowKey(visible)] = visible
	msg, ok := m.seenNow()
	if !ok {
		t.Fatal("the current tag was visible without a seen report")
	}
	type seenTag struct {
		contact, room string
		seq           uint64
	}
	got := seenTag{msg.ContactKey, msg.Room, msg.Seq}
	want := seenTag{homeKey, "studio", r.Through}
	if got != want {
		t.Fatalf("seen report = %+v, want %+v", got, want)
	}
}

func TestFailedSeenCanBeRetriedAfterReadingWaitingRoomsAgain(t *testing.T) {
	r := tagsIn("studio", 1, "codex")
	r.ThroughID = "local-tag"
	m := waitingFor(r)
	m.selectView(roomKey("studio"))
	m.timeline.entries[r.ThroughID] = &entry{}
	m.waitingFollowUp()
	if !m.waiting.inFlight {
		t.Fatal("the visible tag was not reported")
	}
	m.waitingResult(pendingRequest{}, protocol.Message{Type: protocol.TypeError, Code: protocol.ErrInternal})

	// The next successful read still shows the tag, because the broker
	// could not save the first seen report.
	m.waitingResult(pendingRequest{}, protocol.Message{Type: protocol.TypeOperatorRoomResult,
		RoomsWaiting: &protocol.RoomsWaiting{Rooms: []protocol.RoomWaiting{r}, Total: 1}})
	if msg, ok := m.seenNow(); !ok || msg.Seq != r.Through {
		t.Fatalf("tag %d could not be reported again: sequence=%d, available=%v", r.Through, msg.Seq, ok)
	}
}

func TestAHostedAdditionIsNotSeenWhileItsRoomTabIsStillLoading(t *testing.T) {
	r := protocol.RoomWaiting{Contact: homeKey, Room: "studio", AddedAt: at(0), Pairing: 3, Gen: 1}
	m := waitingFor(r)
	m.keepHosted(nil)
	m.selectView(allKey)
	if msg, ok := m.seenNow(); ok {
		t.Fatalf("reported hosted room %q and generation %d as seen from All", msg.Room, msg.RoomGen)
	}
}
