//go:build linux

package server

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestRoomGuestClaimFixtureRecoversTheLinkAndLeaves(t *testing.T) {
	f := openGuestClaimRoom(t, 1)
	f.post(t)
	v := f.guests[0]
	v.link.setOffline(true)
	const task = "reconnect-control"
	operatorEqual(t, "guest claim accepted while offline", v.claim(protocol.TypeClaimSet, task).text("type"), protocol.TypeClaimResult)
	view := f.change(protocol.TypeClaimGet, task, "")
	if _, found := guestClaimFor(t, view, guestClaimAgent, task); found {
		t.Fatal("guest claim reached host while the test link was disconnected")
	}
	v.link.setOffline(false)
	for deadline := time.Now().Add(4 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		v.guest.f.h.SyncMessages(v.guest.key)
		if _, found := guestClaimFor(t, f.change(protocol.TypeClaimGet, task, ""), guestClaimAgent, task); found {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("guest claim did not reach host after reconnect")
		}
	}
	leave := roomOperator(v.guest.f.operatorFixture, map[string]any{
		"type": "operator_room", "room_op": protocol.RoomOpLeaveHosted, "room": guestClaimRoom,
		"contact_key": v.guest.key, "agent_id": guestClaimAgent,
	})
	operatorEqual(t, "guest leaves its hosted room", leave.text("type"), protocol.TypeOperatorRoomResult)
	waitForGuestExit(t, v.host, guestClaimRoom, guestClaimAgent)
}
