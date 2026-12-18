//go:build linux

package server

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// #622: the operator names the paired workspace by name; an unknown one
// is refused and never becomes a local member.
func TestRemoteRoomMemberByWorkspaceName(t *testing.T) {
	sides := newInstantPair(t).sides()
	host, guest := sides[0], sides[1]
	const room = "engineering"
	guest.f.peer("worker", protocol.Version)
	before := host.f.h.MessageSyncStatus(host.key).LastSuccess
	guest.shareRemoteAgents(t, "worker")
	directoryWaitRound(t, host, before)
	roomChange(host.f.operatorFixture, "create", "", room)
	var name string
	if err := host.f.db.QueryRow(`SELECT name FROM peer_contacts WHERE identity_key = ?`, host.key).Scan(&name); err != nil || name == "" {
		t.Fatalf("contact name %q: %v", name, err)
	}
	unknown := roomOperator(host.f.operatorFixture, map[string]any{"type": "operator_room", "room_op": "add", "room": room, "agent_id": "worker", "workspace": "nowhere"})
	operatorEqual(t, "unknown workspace: "+sessionJSON(unknown), unknown.text("code"), protocol.ErrRoomRemote)
	if n := host.f.count("room_members"); n != 0 {
		t.Fatalf("an unknown workspace added %d local members", n)
	}
	added := roomOperator(host.f.operatorFixture, map[string]any{"type": "operator_room", "room_op": "add", "room": room, "agent_id": "worker", "workspace": name})
	operatorEqual(t, "add by name: "+sessionJSON(added), added.text("type"), "operator_room_result")
	if n := host.f.count("room_remote_members"); n != 1 {
		t.Fatalf("remote members %d, want 1", n)
	}
	removed := roomOperator(host.f.operatorFixture, map[string]any{"type": "operator_room", "room_op": "remove", "room": room, "agent_id": "worker", "workspace": name})
	operatorEqual(t, "remove by name: "+sessionJSON(removed), removed.text("type"), "operator_room_result")
	if n := host.f.count("room_remote_members"); n != 0 {
		t.Fatalf("remote members %d after remove", n)
	}
}

// #622: while this side's operator has the link paused, a room copy waits
// in the outbox instead of being dropped, and leaves after resume.
func TestRemoteRoomCopyWaitsWhilePaused(t *testing.T) {
	sides := newInstantPair(t).sides()
	host, guest := sides[0], sides[1]
	const room = "engineering"
	guest.f.peer("worker", protocol.Version)
	before := host.f.h.MessageSyncStatus(host.key).LastSuccess
	guest.shareRemoteAgents(t, "worker")
	directoryWaitRound(t, host, before)
	roomPeer(host.f.operatorFixture, "local", protocol.Version, room)
	host.remoteRoomMember("add", room, "worker")
	pauseServerContact(t, host.f, host.key, true)
	msg := roomOperatorMessage("while-paused", room)
	posted := signedRoomOperator(host.f.operatorFixture, msg)
	operatorEqual(t, "post accepted: "+sessionJSON(posted), posted.text("stage"), "accepted")
	copyState := func() string {
		var state string
		if err := host.f.db.QueryRow(`SELECT state FROM peer_messages WHERE direction = 'out' AND message_id = 'while-paused'`).Scan(&state); err != nil {
			return "missing: " + err.Error()
		}
		return state
	}
	operatorEqual(t, "copy while paused", copyState(), "queued")
	pauseServerContact(t, host.f, host.key, false)
	host.f.h.SyncMessages(host.key)
	deadline := time.Now().Add(10 * time.Second)
	for copyState() != "delivered" && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	operatorEqual(t, "copy after resume", copyState(), "delivered")
}
