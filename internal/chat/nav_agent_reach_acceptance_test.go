package chat_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/protocol"
)

func wideSpaceNav(h *chatHarness) {
	h.input(tea.WindowSizeMsg{Width: 160, Height: 40})
	h.input(chatKey('b', tea.ModCtrl))
}

// An agent its machine didn't share with this one is counted under the
// machine, not listed (#673): nothing to open.
func TestSpaceNavUnsharedAgentsAreCountedNotListed(t *testing.T) {
	h := sharingMarkedSpaceChat(t)
	wideSpaceNav(h)
	side := canvasGoTo(h) // a machine's agents are Go to's (§3)
	v3Contains(t, side, "1 agent not shared")
	if strings.Contains(side, "unshared") {
		t.Fatalf("an unshared agent is listed:\n%s", side)
	}
}

func TestSpaceNavUnavailableAgentsDoNotPrefill(t *testing.T) {
	for _, tc := range []struct{ name, reason string }{
		{"unverified", "sharing not confirmed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := sharingMarkedSpaceChat(t)
			wideSpaceNav(h)
			side := canvasGoTo(h) // a machine's agents are Go to's (§3)
			v3Contains(t, side, tc.reason)
			canvasJumpTo(h, canvasJumpNumber(t, side, tc.name))
			chatEqual(t, "unavailable agent jump does not prefill", h.m.State().Draft, "")
			chatEqual(t, "no send", h.m.State().Intent, nil)
			v3Contains(t, h.m.State().Status, tc.reason)
		})
	}
}

func TestSpaceNavConfirmedAndLegacyAgentsStillPrefill(t *testing.T) {
	for _, name := range []string{"shared", "legacy"} {
		t.Run(name, func(t *testing.T) {
			h := sharingMarkedSpaceChat(t)
			wideSpaceNav(h)
			canvasJumpTo(h, canvasJumpNumber(t, canvasGoTo(h), name))
			chatEqual(t, "address prefilled", h.m.State().Draft, "@"+name+" ")
			chatEqual(t, "no send", h.m.State().Intent, nil)
		})
	}
}

func TestSpaceNavUnconnectedAgentDoesNotReplaceSpaceDraft(t *testing.T) {
	key := "sha256:" + strings.Repeat("5", 64)
	h := spaceChat(t, nil, []protocol.SpaceWorkspace{{Workspace: key, Name: "other", Online: true, Agents: []protocol.SpaceAgent{{Name: "builder", Reach: protocol.SpaceReachNo, Why: protocol.SpaceNotConnected}}}}, nil)
	wideSpaceNav(h)
	setDraft(h, "keep my draft")
	side := canvasGoTo(h) // a machine's agents are Go to's (§3)
	v3Contains(t, side, "not connected")
	canvasJumpTo(h, canvasJumpNumber(t, side, "builder"))
	chatEqual(t, "draft preserved", h.m.State().Draft, "keep my draft")
	v3Contains(t, h.m.State().Status, "not connected")
}
