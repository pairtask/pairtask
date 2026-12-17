//go:build linux

package server

import (
	"testing"
	"time"
)

// Leaving a hosted room must be scoped to the calling guest and host,
// even if their own workspace has a room with exactly the same name.
func TestGuestLeavesOneHostedRoomThroughTool(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	worker := mcpAgent(t, sides[1].f.agent, "worker")
	other := mcpAgent(t, sides[1].f.agent, "other")
	host, guest, local := remoteRoomPairFrom(t, sides, room, "worker", "other")
	mcpTool(t, worker, "join_room", map[string]any{"room": room})
	post := func(id string) {
		t.Helper()
		got := signedRoomOperator(host.f.operatorFixture, roomOperatorMessage(id, room))
		operatorEqual(t, "post", got.text("stage"), "accepted")
		nextMessage(local)
	}
	post("before-leaving")
	mcpMessage(t, worker)
	first := mcpMessage(t, other)
	checkGuestDelivery(t, guest, first.MessageID, 1)
	mcpTool(t, worker, "leave_room", map[string]any{"room": room, "workspace": guest.key})
	rows := mcpTool(t, worker, "list_rooms", map[string]any{})
	localRooms, _ := rows["rooms"].([]any)
	if len(localRooms) != 1 || localRooms[0] != room {
		t.Fatalf("local room changed: %v", rows)
	}
	waitForGuestExit(t, host, room, "worker")
	post("after-leaving")
	msg := mcpMessage(t, other)
	if msg.Remote == nil || msg.Remote.Room != room {
		t.Fatalf("unrelated guest lost room delivery: %+v", msg.Remote)
	}
	checkGuestDelivery(t, guest, msg.MessageID, 0)
	host.remoteRoomMember("add", room, "worker")
	post("after-explicit-add")
	again := mcpMessage(t, other)
	checkGuestDelivery(t, guest, again.MessageID, 1)
}

func checkGuestDelivery(t *testing.T, guest instantSide, id string, want int) {
	t.Helper()
	var n int
	operatorNoError(t, guest.f.db.QueryRow("SELECT count(*) FROM durable_inbox WHERE message_id=? AND agent_id='worker'", id).Scan(&n))
	operatorEqual(t, "worker copies of "+id, n, want)
}

func waitForGuestExit(t *testing.T, host instantSide, room, agent string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		operatorNoError(t, host.f.db.QueryRow("SELECT count(*) FROM room_remote_members WHERE room_id=? AND contact=? AND agent_id=?", room, host.key, agent).Scan(&n))
		if n == 0 {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("host still lists the guest who left")
}
