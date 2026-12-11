package chat_test

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A pick holds only while its tag stays in the draft: the same tag typed
// afterwards is read afresh.
func TestSpaceTabATagTypedAgainIsNoLongerThePick(t *testing.T) {
	contacts := []protocol.PairingContactView{spaceContact(twinAKey, "own-a", true), spaceContact(twinBKey, "own-b", true)}
	a := protocol.SpaceWorkspace{Workspace: twinAKey, Name: "own-a", GivenName: "Work", Agents: []protocol.SpaceAgent{{Name: "builder"}}}
	b := protocol.SpaceWorkspace{Workspace: twinBKey, Name: "own-b", GivenName: "Other", Agents: []protocol.SpaceAgent{{Name: "builder"}}}
	h := spaceChat(t, contacts, []protocol.SpaceWorkspace{a, b}, nil)
	v2Type(h, "@")
	pairedTabPick(t, h, "builder@Work")
	a.GivenName, b.GivenName = "Moved", "Work"
	updateSpaceTab(h, "active", 2)
	h.reply(h.take(protocol.TypeOperatorSpace), protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{StatusKnown: true, People: []protocol.SpacePerson{{Name: "Team", Role: "member", Workspaces: []protocol.SpaceWorkspace{spaceSelf, a, b}}}}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	for range len("@builder@Work ") {
		h.input(chatKey(tea.KeyBackspace, 0))
	}
	chatEqual(t, "draft emptied", h.m.State().Draft, "")
	v2Type(h, "@builder@Work hello")
	h.input(chatKey(tea.KeyEnter, 0))
	chatEqual(t, "a typed tag goes by the name now", takeSend(t, h).ContactKey, twinBKey)
}

// A machine keeps answering to the name it shows when another was only
// once called that: the Pairbook gave the other one another name.
func TestSpaceTabAnOwnNameIsNotSharedWithARenamedMachine(t *testing.T) {
	contacts := []protocol.PairingContactView{spaceContact(twinAKey, "Mac", true), spaceContact(twinBKey, "Mac", true)}
	h := spaceChat(t, contacts, []protocol.SpaceWorkspace{
		{Workspace: twinAKey, Name: "Mac", Agents: []protocol.SpaceAgent{{Name: "builder"}}},
		{Workspace: twinBKey, Name: "Mac", GivenName: "Laptop", Agents: []protocol.SpaceAgent{{Name: "builder"}}},
	}, nil)
	requirePicks(t, h, "builder@Mac", "builder@Laptop")
}
