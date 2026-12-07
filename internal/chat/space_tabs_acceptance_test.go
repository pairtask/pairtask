package chat_test

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

const joinedSpaceID = "0123456789abcdef0123456789abcdef"

func TestSpaceTabsReadPinnedSpacesInChat(t *testing.T) {
	caps := append(slices.Clone(protocol.SessionCapabilities), "space_tabs")
	h := newChatHarnessCaps(t, chat.DefaultBounds(), caps)
	inbox, history := h.baseline()
	h.reply(inbox, chatInbox())
	h.reply(history, chatHistory())
	req := h.take(protocol.TypeOperatorSpace)
	chatEqual(t, "space read op", req.SpaceRequest.Op, protocol.SpaceOpMapStatus)
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{
		Pins: []protocol.SpacePin{{Space: joinedSpaceID, Name: "Engineering", Directory: "https://book.example"}},
		Maps: []protocol.SpaceMapStatus{{Space: joinedSpaceID, State: "pending"}},
	}})
	h.await(func() bool {
		for _, c := range h.m.State().Conversations {
			if strings.Contains(c.Label, "Engineering") {
				return true
			}
		}
		return false
	})
	h.input(chatKey(tea.KeyTab, 0))
	v3Contains(t, ansi.Strip(h.m.View().Content), "Waiting for")
	v3Contains(t, ansi.Strip(h.m.View().Content), "Engineering")
}

func TestSpaceTabsJoinOpensAndPreservesDraft(t *testing.T) {
	h := spaceTabsHarness(t)
	v2Type(h, "keep my unsent draft")
	updateSpaceTab(h, "pending", 0)
	h.await(func() bool { return h.m.State().Selected == "space:"+joinedSpaceID })
	v3Contains(t, ansi.Strip(h.m.View().Content), "Waiting for")
	v3Contains(t, h.m.State().Audience.Error, "read-only")
	v2Type(h, "not a broadcast")
	h.input(chatKey(tea.KeyEnter, 0))
	chatEqual(t, "space cannot send", h.m.State().Intent == nil, true)
	chatEqual(t, "no message write", h.m.State().InFlight, 0)
	h.input(chatKey(tea.KeyTab, tea.ModShift))
	chatEqual(t, "All restored", h.m.State().SelectedAll, true)
	chatEqual(t, "All draft restored", h.m.State().Draft, "keep my unsent draft")
}

func TestSpaceTabsMapChangeDiscardsOldPeople(t *testing.T) {
	h := spaceTabsHarness(t)
	updateSpaceTab(h, "pending", 0)
	h.await(func() bool { return h.m.State().Selected == "space:"+joinedSpaceID })
	updateSpaceTab(h, "active", 1)
	oldRoster := h.take(protocol.TypeOperatorSpace)
	chatEqual(t, "people read", oldRoster.SpaceRequest.Op, protocol.SpaceOpMapPeople)
	updateSpaceTab(h, "refused", 2)
	h.await(func() bool { return strings.Contains(ansi.Strip(h.m.View().Content), "Refused") })
	h.reply(oldRoster, spacePeople("No longer visible"))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	if strings.Contains(ansi.Strip(h.m.View().Content), "No longer visible") {
		t.Fatal("stale roster shown")
	}
	updateSpaceTab(h, "active", 3)
	freshRoster := h.take(protocol.TypeOperatorSpace)
	chatEqual(t, "new map requests people", freshRoster.SpaceRequest.Op, protocol.SpaceOpMapPeople)
	h.reply(freshRoster, spacePeople("Current member"))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v2Command(h, "/agents") // the space's machines (#557)
	h.await(func() bool { return strings.Contains(ansi.Strip(h.m.View().Content), "Current-member") })
	v3Contains(t, ansi.Strip(h.m.View().Content), "online")
	if strings.Contains(ansi.Strip(h.m.View().Content), "No-longer-visible") {
		t.Fatal("stale roster listed")
	}
	h.input(chatKey(tea.KeyEscape, 0))
	h.input(chat.SpaceTabsTick{Gen: 1})
	h.reply(h.take(protocol.TypeOperatorSpace), protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{}})
	h.await(func() bool { return h.m.State().SelectedAll })
	for _, c := range h.m.State().Conversations {
		if c.ID == "space:"+joinedSpaceID {
			t.Fatal("left space still has a tab")
		}
	}
}

func spaceTabsHarness(t *testing.T) *chatHarness {
	t.Helper()
	caps := append(slices.Clone(protocol.SessionCapabilities), protocol.CapabilitySpaceTabs)
	h := newChatHarnessCaps(t, chat.DefaultBounds(), caps)
	i, history := h.baseline()
	h.reply(i, chatInbox())
	h.reply(history, chatHistory())
	h.reply(h.take(protocol.TypeOperatorSpace), protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	return h
}

func updateSpaceTab(h *chatHarness, state string, version uint64) {
	h.t.Helper()
	h.input(chat.SpaceTabsTick{Gen: 1})
	req := h.take(protocol.TypeOperatorSpace)
	chatEqual(h.t, "map status read", req.SpaceRequest.Op, protocol.SpaceOpMapStatus)
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{
		Pins: []protocol.SpacePin{{Space: joinedSpaceID, Name: "Engineering", Directory: "https://book.example"}},
		Maps: []protocol.SpaceMapStatus{{Space: joinedSpaceID, State: state, Mark: &protocol.SpaceMark{Version: version, Digest: "mark"}}},
	}})
}

func spacePeople(name string) protocol.Message {
	return protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{StatusKnown: true, People: []protocol.SpacePerson{{Name: name, Role: "member", Workspaces: []protocol.SpaceWorkspace{{Workspace: "machine", Name: strings.ReplaceAll(name, " ", "-"), Online: true, Agents: []protocol.SpaceAgent{{Name: "agent"}}}}}}}}
}
