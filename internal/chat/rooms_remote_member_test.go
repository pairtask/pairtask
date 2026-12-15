package chat

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// #622: /rooms add NAME @agent@workspace names a paired workspace's agent.
func TestRoomMemberRequestSplitsWorkspace(t *testing.T) {
	for id, want := range map[string][2]string{
		"worker":        {"worker", ""},
		"worker@studio": {"worker", "studio"},
		"a@b@studio":    {"a@b", "studio"},
		"worker@":       {"worker@", ""},
	} {
		req := qualifiedMember(protocol.Message{Type: protocol.TypeOperatorRoom, RoomOp: protocol.RoomOpAdd, Room: "project", AgentID: id})
		got := [2]string{req.AgentID, req.Workspace}
		if got != want {
			t.Errorf("%s: %+v", id, req)
		}
	}
}

func TestRemoteMemberTextMarksRemote(t *testing.T) {
	if got := remoteMemberText(nil); got != "" {
		t.Fatalf("no remote members: %q", got)
	}
	got := remoteMemberText([]protocol.RoomRemoteMember{{Agent: "worker", Workspace: "studio"}, {Agent: "x", Workspace: "home"}})
	if got != "  · remote: worker@studio, x@home" {
		t.Fatalf("remote members: %q", got)
	}
}
