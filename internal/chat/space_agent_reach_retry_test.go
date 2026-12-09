package chat_test

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestSpaceRetryDoesNotSendToAgentWhoseSharingIsNoLongerConfirmed(t *testing.T) {
	for _, reach := range []string{protocol.SpaceReachNo, protocol.SpaceReachUnknown} {
		t.Run(reach, func(t *testing.T) {
			contacts, machines := teamMachines()
			h := spaceChat(t, contacts, machines, nil)
			refuseOneOfTwo(h)
			machines[1].Agents = []protocol.SpaceAgent{{Name: "reviewer", Reach: reach, Why: protocol.SpaceNotShared}}
			updateSpaceTab(h, "active", 2)
			h.reply(h.take(protocol.TypeOperatorSpace), protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{StatusKnown: true,
				People: []protocol.SpacePerson{{Name: "Team", Role: "member", Workspaces: append([]protocol.SpaceWorkspace{spaceSelf}, machines...)}}}})
			h.await(func() bool { return h.m.State().InFlight == 0 })
			h.input(chatKey(tea.KeyEnter, 0))
			chatEqual(t, "no retry after sharing changes", h.m.State().InFlight, 0)
			v3Contains(t, h.m.State().Status, "reviewer:")
		})
	}
}
