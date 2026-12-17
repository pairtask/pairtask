//go:build linux

package server

import (
	"fmt"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// A full host inbox belongs to its agent, never to the human or room.
func fillRoomInboxes(t *testing.T, side instantSide, room string) {
	t.Helper()
	f := side.f.operatorFixture
	filler, _ := roomPeer(f, "filler", protocol.Version)
	for _, name := range []string{"stalled-one", "stalled-two"} {
		p, _ := roomPeer(f, name, protocol.Version, room)
		for i := range store.MaxPendingMessages {
			id := fmt.Sprintf("%s-%d", name, i)
			roomRecipients(t, roomSend(filler, roomMessage(id, name)), name)
			p.frame()
		}
	}
}

func checkHealthyRoomCopy(t *testing.T, side instantSide, local *sessionProbe, room string) {
	t.Helper()
	got := nextMessage(local)
	operatorEqual(t, "room", got.Room, room)
	operatorEqual(t, "origin", got.Origin, protocol.OriginRemote)
	checkPersonCopy(t, side, got.MessageID, 1)
	var stalled int
	operatorNoError(t, side.f.db.QueryRow("SELECT count(*) FROM durable_inbox WHERE message_id=? AND agent_id IN ('stalled-one','stalled-two')", got.MessageID).Scan(&stalled))
	operatorEqual(t, "full inbox copies", stalled, 0)
}

func TestRemoteRoomAgentPastTwoFullHostInboxes(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	worker := &sessionProbe{operatorPeer: sides[1].f.peer("worker", protocol.Version)}
	host, guest, local := remoteRoomPairFrom(t, sides, room, "worker")
	fillRoomInboxes(t, host, room)
	post := roomMessage("guest-agent-post", "")
	post["workspace"], post["room"] = guest.key, room
	operatorEqual(t, "accepted", roomSend(worker, post).text("stage"), "accepted")
	checkHealthyRoomCopy(t, host, local, room)
}

func TestRemoteRoomPersonPastTwoFullHostInboxes(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	host, guest := sides[0], sides[1]
	local, _ := roomPeer(host.f.operatorFixture, "local", protocol.Version, room)
	host.personRoomChange("add_person", room)
	root := signedRoomOperator(host.f.operatorFixture, roomOperatorMessage("root", room))
	operatorEqual(t, "host post", root.text("stage"), "accepted")
	nextMessage(local)
	parent := guest.awaitPersonRoomCopy(room, "root")
	fillRoomInboxes(t, host, room)
	var epoch int64
	operatorNoError(t, guest.f.db.QueryRow("SELECT pairing_epoch FROM peer_contacts WHERE identity_key=?", guest.key).Scan(&epoch))
	req := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: "room_post", ContactKey: guest.key,
		ContactEpoch: epoch, Room: room, InReplyTo: parent.MessageID, ContactText: "guest reply",
		ContactParent: parent.Remote.MessageID, MessageID: "c4b30234-b05b-4746-9575-9027ab11a9b2"}
	reply := guest.f.signedSend(req)
	operatorEqual(t, "person post result", reply.Type, protocol.TypeOperatorContactResult)
	checkHealthyRoomCopy(t, host, local, room)
}
