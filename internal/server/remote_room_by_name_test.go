//go:build linux

package server

import (
	"testing"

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
