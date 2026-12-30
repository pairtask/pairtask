//go:build linux

package server

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// memberRooms is the guest operator's snapshot, over its session p, of
// rooms on the host it is in, polled until want holds or the deadline.
func memberRooms(t *testing.T, p *sessionProbe, guest instantSide, want func([]string) bool) []string {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for {
		r, _ := p.request("operator_snapshot", nil)
		snap := sessionDecode[protocol.OperatorSnapshot](t, r, "snapshot")
		var rooms []string
		for _, l := range snap.MemberRooms {
			if l.Contact != guest.key {
				continue
			}
			for _, r := range l.Rooms {
				rooms = append(rooms, r.Room)
			}
		}
		if want(rooms) || time.Now().After(deadline) {
			return rooms
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// The guest's operator snapshot lists a room on the host as soon as its
// person is added, before any post, and drops it when the person is
// removed: what the chat's room tab is built from.
func TestSnapshotListsRoomsOnOtherMachinesBeforeAnyPost(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	mcpAgent(t, sides[1].f.agent, "worker")
	host, guest, _ := remoteRoomPairFrom(t, sides, room, "worker")
	p := sessionOpen(guest.f.operatorFixture)
	defer p.Close()
	host.personRoomChange("add_person", room)
	if got := memberRooms(t, p, guest, func(r []string) bool { return len(r) == 1 }); len(got) != 1 || got[0] != room {
		t.Fatalf("listed %v, want [%s]", got, room)
	}
	host.personRoomChange("remove_person", room)
	if got := memberRooms(t, p, guest, func(r []string) bool { return len(r) == 0 }); len(got) != 0 {
		t.Fatalf("still listed %v after removal", got)
	}
}
