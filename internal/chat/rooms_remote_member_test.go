package chat

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// #622: /room add NAME @agent@workspace names a paired workspace's agent.
func TestRoomMemberRequestSplitsWorkspace(t *testing.T) {
	for id, want := range map[string][2]string{
		"worker":        {"worker", ""},
		"worker@studio": {"worker", "studio"},
		"a@b@studio":    {"a@b", "studio"},
		"worker@":       {"worker@", ""},
	} {
		req := roomMemberRequest(protocol.RoomOpAdd, "project", id)
		if req.AgentID != want[0] || req.Workspace != want[1] || req.Room != "project" || req.Type != protocol.TypeOperatorRoom {
			t.Errorf("%s: %+v", id, req)
		}
	}
}
