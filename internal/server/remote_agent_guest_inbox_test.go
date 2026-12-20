//go:build linux

package server

import (
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// No person belongs to this room on the guest workspace. The agent
// with room for a copy can still receive and answer the host (#715).
func TestGuestAgentRoomPastFullInboxes(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	fillRoomInboxes(t, sides[1], "other-room")
	worker, _ := roomPeer(sides[1].f.operatorFixture, "worker", protocol.Version)
	members := []string{"stalled-one", "stalled-two", "worker"}
	host, guest, local := remoteRoomPairFrom(t, sides, room, members...)
	post := roomOperatorMessage("for-guests", room)
	post["mentions"] = []string{"worker@" + host.key, "stalled-one@" + host.key}
	got := signedRoomOperator(host.f.operatorFixture, post)
	operatorEqual(t, "host post", got.text("stage"), "accepted")
	nextMessage(local)
	copy := nextMessage(worker)
	if copy.Remote == nil || copy.Remote.Room != room {
		t.Fatal("missing hosted room")
	}
	if copy.Assignment == nil {
		t.Fatal("missing worker assignment")
	}
	if !slices.Equal(copy.Group, members) {
		t.Fatalf("group %v, want %v", copy.Group, members)
	}
	checkGuestAgentRows(t, guest, copy.MessageID)

	answer := roomMessage("worker-answer", "")
	answer["workspace"], answer["in_reply_to"] = guest.key, copy.MessageID
	operatorEqual(t, "worker answers", roomSend(worker, answer).text("stage"), "accepted")
	reply := nextMessage(local)
	operatorEqual(t, "reply parent", reply.InReplyTo, "for-guests")
	checkPersonCopy(t, host, reply.MessageID, 1)
}

func checkGuestAgentRows(t *testing.T, guest instantSide, id string) {
	t.Helper()
	var inbox, assigned, excluded string
	db := guest.f.db
	operatorNoError(t, db.QueryRow("SELECT group_concat(agent_id) FROM durable_inbox WHERE message_id=?", id).Scan(&inbox))
	operatorEqual(t, "only the worker's inbox", inbox, "worker")
	operatorNoError(t, db.QueryRow("SELECT group_concat(agent_id) FROM assignments WHERE operator_message_id=?", id).Scan(&assigned))
	operatorEqual(t, "only the worker's assignment", assigned, "worker")
	operatorNoError(t, db.QueryRow("SELECT agents FROM broadcast_exclusions WHERE message_id=?", id).Scan(&excluded))
	operatorEqual(t, "missed agents", excluded, `["stalled-one","stalled-two"]`)
}
