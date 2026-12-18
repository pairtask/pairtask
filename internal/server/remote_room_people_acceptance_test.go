//go:build linux

package server

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Check the durable operator inbox after the agent has received the same
// import. The two recipients share a workspace, never a membership.
func checkPersonCopy(t *testing.T, side instantSide, id string, want int) {
	t.Helper()
	var n int
	operatorNoError(t, side.f.db.QueryRow("SELECT count(*) FROM durable_inbox WHERE message_id=? AND agent_id='operator'", id).Scan(&n))
	operatorEqual(t, "operator copies of "+id, n, want)
}

func TestRemoteRoomAgentMembershipDoesNotAddTheirPerson(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	worker := mcpAgent(t, sides[1].f.agent, "worker")
	host, guest, local := remoteRoomPairFrom(t, sides, room, "worker")
	got := signedRoomOperator(host.f.operatorFixture, roomOperatorMessage("host-question", room))
	operatorEqual(t, "host post", got.text("stage"), "accepted")
	nextMessage(local)
	copy := mcpMessage(t, worker)
	operatorEqual(t, "remote copy", copy.Origin, protocol.OriginRemote)
	checkPersonCopy(t, guest, copy.MessageID, 0)
	mcpTool(t, worker, "send", map[string]any{"workspace": guest.key, "room": room, "text": "from guest", "message_id": "worker-response"})
	posted := nextMessage(local)
	operatorEqual(t, "guest post", posted.Room, room)
	checkPersonCopy(t, host, posted.MessageID, 1)
}

func (side instantSide) personRoomChange(op, room string) {
	t := side.f.t
	t.Helper()
	req := map[string]any{"type": "operator_room", "room_op": op, "room": room, "contact_key": side.key}
	if op == "leave_hosted" {
		req["person"] = true
	}
	got := roomOperator(side.f.operatorFixture, req)
	operatorEqual(t, op+": "+sessionJSON(got), got.text("type"), "operator_room_result")
}

func (guest instantSide) awaitPersonRoomCopy(room, id string) protocol.Message {
	t := guest.f.t
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, m := range inboxReadPage(guest.f.operatorFixture, 0, 0, 32).Messages {
			if m.Remote == nil || m.Remote.MessageID != id {
				continue
			}
			operatorEqual(t, "origin", m.Origin, protocol.OriginRemote)
			operatorEqual(t, "remote room", m.Remote.Room, room)
			operatorEqual(t, "host key", m.Remote.Contact, guest.key)
			operatorEqual(t, "local room", m.Room, "")
			return m
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("guest operator missing copy of %s", id)
	return protocol.Message{}
}

func TestRemoteRoomPersonAndAgentLeaveSeparately(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	worker := mcpAgent(t, sides[1].f.agent, "worker")
	host, guest, local := remoteRoomPairFrom(t, sides, room, "worker")
	roomChange(guest.f.operatorFixture, "create", "", room)
	post := func(id string) {
		t.Helper()
		got := signedRoomOperator(host.f.operatorFixture, roomOperatorMessage(id, room))
		operatorEqual(t, id, got.text("stage"), "accepted")
		nextMessage(local)
	}
	post("before-person")
	before := mcpMessage(t, worker)
	host.personRoomChange("add_person", room)
	post("both")
	both := mcpMessage(t, worker)
	person := guest.awaitPersonRoomCopy(room, "both")
	operatorEqual(t, "one import for both members", person.MessageID, both.MessageID)
	checkPersonCopy(t, guest, before.MessageID, 0)
	checkPersonCopy(t, guest, both.MessageID, 1)
	guest.personRoomChange("leave_hosted", room)
	waitForGuestExit(t, host, room, "")
	post("worker-only")
	after := mcpMessage(t, worker)
	checkPersonCopy(t, guest, after.MessageID, 0)
	host.personRoomChange("add_person", room)
	mcpTool(t, worker, "leave_room", map[string]any{"workspace": guest.key, "room": room})
	waitForGuestExit(t, host, room, "worker")
	post("person-only")
	last := guest.awaitPersonRoomCopy(room, "person-only")
	checkGuestDelivery(t, guest, last.MessageID, 0)
	checkPersonCopy(t, guest, after.MessageID, 0)
	host.personRoomChange("remove_person", room)
	waitForGuestExit(t, host, room, "")
}

// A person can participate without sharing any agent. Their local room
// of the same name must neither receive the copy nor authorize a post.
func TestRemoteRoomPersonPostsOnlyToExplicitHost(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	host, guest := sides[0], sides[1]
	local, _ := roomPeer(host.f.operatorFixture, "local", protocol.Version, room)
	roomPeer(guest.f.operatorFixture, "worker", protocol.Version, room)
	host.personRoomChange("add_person", room)
	got := signedRoomOperator(host.f.operatorFixture, roomOperatorMessage("host-post", room))
	operatorEqual(t, "host post", got.text("stage"), "accepted")
	nextMessage(local)
	copy := guest.awaitPersonRoomCopy(room, "host-post")
	checkGuestDelivery(t, guest, copy.MessageID, 0)
	var epoch int64
	operatorNoError(t, guest.f.db.QueryRow("SELECT pairing_epoch FROM peer_contacts WHERE identity_key=?", guest.key).Scan(&epoch))
	req := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: "room_post", ContactKey: guest.key,
		ContactEpoch: epoch, Room: room, ContactText: "reply from person", InReplyTo: copy.MessageID,
		ContactParent: copy.Remote.MessageID, MessageID: "9ca7a434-3b59-425e-ae31-601c2db31cee"}
	reply := guest.f.signedSend(req)
	operatorEqual(t, "person post result", reply.Type, protocol.TypeOperatorContactResult)
	answer := nextMessage(local)
	operatorEqual(t, "remote guest", answer.Origin, protocol.OriginRemote)
	operatorEqual(t, "host room", answer.Room, room)
	operatorEqual(t, "host parent", answer.InReplyTo, "host-post")
	if answer.Remote == nil || answer.Remote.Contact != host.key {
		t.Fatalf("guest identity lost: %+v", answer.Remote)
	}
	checkPersonCopy(t, host, answer.MessageID, 1)
	guest.personRoomChange("leave_hosted", room)
	waitForGuestExit(t, host, room, "")
	req.MessageID = "6357bc0d-378a-413f-ae95-ce63b19fa375"
	req.InReplyTo, req.ContactParent = "", ""
	out := guest.f.signedSend(req)
	if out.Type == protocol.TypeError {
		return
	}
	if out.PeerDelivery == nil || out.PeerDelivery.State != protocol.PeerNotSent {
		t.Fatalf("local room authorized post after leaving: %+v", out)
	}
}
