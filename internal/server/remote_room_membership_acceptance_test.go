//go:build linux

package server

import (
	"encoding/json"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Use the paired transport and the operator socket at each end. Identical
// local and remote agent names must still resolve to different inboxes.
func TestRemoteRoomMembershipAcceptanceOnlyNewMessagesWhileMember(t *testing.T) {
	sides := newInstantPair(t).sides()
	host, guest := sides[0], sides[1]
	const room = "project"
	const agent = "worker"
	remote := guest.f.peer(agent, protocol.Version)
	before := host.f.h.MessageSyncStatus(host.key).LastSuccess
	guest.shareRemoteAgents(t, agent)
	directoryWaitRound(t, host, before)

	roomChange(host.f.operatorFixture, "create", "", room)
	local, _ := roomPeer(host.f.operatorFixture, agent, protocol.Version, room)
	send := func(id string) {
		t.Helper()
		msg := roomOperatorMessage(id, room)
		msg["payload"] = map[string]string{"text": id}
		response := signedRoomOperator(host.f.operatorFixture, msg)
		operatorEqual(t, "operator room send "+id, response.text("stage"), "accepted")
		operatorEqual(t, "local member receives "+id, local.frame().text("message_id"), id)
	}
	send("before-entry")
	host.remoteRoomMember("add", room, agent)
	send("first-member-message")

	readText := func(want string) {
		t.Helper()
		got := remote.read()
		operatorEqual(t, "remote provenance", got.Origin, protocol.OriginRemote)
		if got.Remote == nil || got.Remote.Contact != guest.key {
			t.Fatalf("missing original workspace on remote delivery: %+v", got.Remote)
		}
		var payload struct{ Text string }
		operatorNoError(t, json.Unmarshal(got.Payload, &payload))
		operatorEqual(t, "first eligible room message", payload.Text, want)
	}
	readText("first-member-message")
	host.remoteRoomMember("remove", room, agent)
	send("during-absence")
	host.remoteRoomMember("add", room, agent)
	send("after-rejoin")
	readText("after-rejoin")
}

func (host instantSide) remoteRoomMember(op, room, agent string) {
	t := host.f.t
	t.Helper()
	resp := roomOperator(host.f.operatorFixture, map[string]any{
		"type": "operator_room", "room_op": op, "room": room,
		"agent_id": agent, "contact_key": host.key,
	})
	operatorEqual(t, "operator remote "+op+": "+sessionJSON(resp), resp.text("type"), "operator_room_result")
}

func TestRemoteRoomMembershipAcceptanceGuestPostReachesLocalAndOtherGuest(t *testing.T) {
	sides := newInstantPair(t).sides()
	host, guest := sides[0], sides[1]
	const room = "engineering"
	first := &sessionProbe{operatorPeer: guest.f.peer("first", protocol.Version)}
	second := guest.f.peer("second", protocol.Version)
	before := host.f.h.MessageSyncStatus(host.key).LastSuccess
	guest.shareRemoteAgents(t, "first", "second")
	directoryWaitRound(t, host, before)
	local, _ := roomPeer(host.f.operatorFixture, "local", protocol.Version, room)
	for _, id := range []string{"first", "second"} {
		host.remoteRoomMember("add", room, id)
	}
	first.send(map[string]any{
		"type": "msg", "message_id": "guest-post", "workspace": guest.key,
		"room": room, "durable": true, "ack_requested": true,
		"payload": map[string]string{"text": "guest progress"},
	})
	operatorEqual(t, "guest post accepted", first.frame().text("stage"), "accepted")
	got := local.read()
	operatorEqual(t, "local room", got.Room, room)
	operatorEqual(t, "scope is the room", got.To, protocol.Broadcast)
	operatorEqual(t, "guest remains remote", got.Origin, protocol.OriginRemote)
	if got.Remote == nil {
		t.Fatalf("guest post lacks its original workspace and sender: %+v", got.Remote)
	}
	operatorEqual(t, "original workspace", got.Remote.Contact, host.key)
	operatorEqual(t, "original guest", got.Remote.Sender, "first")
	relayed := second.read()
	operatorEqual(t, "relayed guest origin", relayed.Origin, protocol.OriginRemote)
	var payload struct{ Text string }
	operatorNoError(t, json.Unmarshal(relayed.Payload, &payload))
	operatorEqual(t, "second guest on same workspace sees first guest's post", payload.Text, "guest progress")
}

func TestRemoteRoomMembershipAcceptanceRefusesUnsharedAgent(t *testing.T) {
	sides := newInstantPair(t).sides()
	host, guest := sides[0], sides[1]
	guest.f.peer("private", protocol.Version)
	roomChange(host.f.operatorFixture, "create", "", "alpha")
	r := roomOperator(host.f.operatorFixture, map[string]any{
		"type": "operator_room", "room_op": "add", "room": "alpha", "agent_id": "private", "contact_key": host.key,
	})
	operatorEqual(t, "only shared agents can be enrolled", r.text("type"), protocol.TypeError)
	operatorEqual(t, "refusal leaves no local membership", host.f.count("room_members"), 0)
}
