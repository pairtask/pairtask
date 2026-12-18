//go:build linux

package server

import (
	"testing"

	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

// The full inboxes are on the receiving workspace this time. The
// operator and a healthy member should still see the same room copy.
func TestRoomPersonCopyPastFullGuestInboxes(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	fillRoomInboxes(t, sides[1], "other-room")
	worker, _ := roomPeer(sides[1].f.operatorFixture, "worker", protocol.Version)
	host, guest, local := remoteRoomPairFrom(t, sides, room, "worker", "stalled-one", "stalled-two")
	host.personRoomChange("add_person", room)
	post := roomOperatorMessage("for-guests", room)
	post["mentions"] = []string{"worker@" + host.key, "stalled-one@" + host.key}
	got := signedRoomOperator(host.f.operatorFixture, post)
	operatorEqual(t, "host post", got.text("stage"), "accepted")
	nextMessage(local)
	person := guest.awaitPersonRoomCopy(room, "for-guests")
	healthy := nextMessage(worker)
	// The copy for the person and agents shares a group envelope.
	// Its room belongs to the host, so the local room field is empty.
	history, inbox := guest.operatorPages()
	if err := chat.CheckHistory(protocol.PageRequest{}, &history); err != nil {
		t.Errorf("guest history after a mixed room copy: %v", err)
	}
	if err := chat.CheckInbox(protocol.PageRequest{}, &inbox); err != nil {
		t.Errorf("guest inbox after a mixed room copy: %v", err)
	}
	operatorEqual(t, "healthy copy", healthy.MessageID, person.MessageID)
	if healthy.Assignment == nil {
		t.Fatal("healthy member has no assignment")
	}
	var assigned string
	operatorNoError(t, guest.f.db.QueryRow("SELECT group_concat(agent_id) FROM assignments WHERE operator_message_id=?", person.MessageID).Scan(&assigned))
	operatorEqual(t, "only the delivered assignment", assigned, "worker")
	checkPersonCopy(t, guest, person.MessageID, 1)
	var stalled int
	operatorNoError(t, guest.f.db.QueryRow("SELECT count(*) FROM durable_inbox WHERE message_id=? AND agent_id IN ('stalled-one','stalled-two')", person.MessageID).Scan(&stalled))
	operatorEqual(t, "full inbox copies", stalled, 0)
	var excluded string
	operatorNoError(t, guest.f.db.QueryRow("SELECT agents FROM broadcast_exclusions WHERE message_id=?", person.MessageID).Scan(&excluded))
	operatorEqual(t, "excluded agents", excluded, `["stalled-one","stalled-two"]`)
}
