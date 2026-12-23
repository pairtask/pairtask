package chat_test

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Go to is a picker over the active conversation map. Typing in it
// cannot change the unsent draft or send anything.
func TestChatDesignGoToEscapeRestoresDraft(t *testing.T) {
	h := canvasNavChat(t, 160, []string{"claude-1", "codex-1"})
	const draft = "my unsent text"
	v2Type(h, draft)
	for _, width := range []int{160, 80} {
		h.input(tea.WindowSizeMsg{Width: width, Height: 34})
		checkGoToSearch(t, h, width)
		h.input(chatKey(tea.KeyEscape, 0))
		chatEqual(t, "go to keeps All selected", h.m.State().SelectedAll, true)
		chatEqual(t, "go to keeps the draft", h.m.State().Draft, draft)
		v2FrameFits(t, h, width, 34)
	}
}

func checkGoToSearch(t *testing.T, h *chatHarness, width int) {
	t.Helper()
	h.input(chatKey('g', tea.ModCtrl))
	view := ansi.Strip(h.m.View().Content)
	if !strings.Contains(view, "Go to ") || !strings.Contains(view, "codex-space") {
		t.Fatalf("%d: Go to lacks its heading or the shared remote agent", width)
	}
	v2Type(h, "CoDeX-SpAcE")
	filtered := ansi.Strip(h.m.View().Content)
	v3Contains(t, filtered, "codex-space")
	chatEqual(t, "case-insensitive lookup found the shared agent", strings.Contains(filtered, "Nothing called"), false)
	v2Type(h, "-no-such-agent")
	v3Contains(t, ansi.Strip(h.m.View().Content), "Nothing called")
	if h.m.State().Intent != nil {
		t.Error("Go to sent a message")
	}
}

func TestChatDesignGoToSharedAgentAndJumpAgree(t *testing.T) {
	h := canvasNavChat(t, 160, []string{"claude-1", "codex-1"})
	h.input(chatKey('g', tea.ModCtrl))
	plain := ansi.Strip(h.m.View().Content)
	if !strings.Contains(plain, "Go to ") {
		t.Fatal("Ctrl+G did not open Go to")
	}
	number := canvasJumpNumber(t, plain, "claude-remote")
	v2Type(h, "claude-remote")
	h.input(chatKey(tea.KeyEnter, 0))
	checkGoToSharedAgent(t, h, "direct search")

	byNumber := canvasNavChat(t, 160, []string{"claude-1", "codex-1"})
	v2Command(byNumber, fmt.Sprintf("/jump %d", number))
	checkGoToSharedAgent(t, byNumber, "/jump")
}

func checkGoToSharedAgent(t *testing.T, h *chatHarness, path string) {
	t.Helper()
	chatEqual(t, path+" opens the paired machine", canvasSelectedNavKey(h), bobKey)
	chatEqual(t, path+" addresses the machine's agent", h.m.State().Draft, "@claude-remote ")
	if h.m.State().Intent != nil {
		t.Errorf("%s sent a message", path)
	}
}

func TestChatDesignClosedMachineRollupKeepsUnpairedNamesOut(t *testing.T) {
	h := canvasNavChat(t, 160, []string{"claude-1", "codex-1"})
	left := canvasSidebar(h)
	// The border cell is outside the contents returned by canvasSidebar.
	// Use a complete model row to check its position without padding loss.
	full := strings.Split(ansi.Strip(h.m.View().Content), "\n")
	rule, _, ok := strings.Cut(full[0], "│")
	if !ok || ansi.StringWidth(rule) != 31 {
		t.Errorf("sidebar default is not 32 cells including its rule: first row %q", full[0])
	}
	chatEqual(t, "unpaired machine stays inside the rollup", strings.Contains(left, "dave-laptop"), false)
	v3Contains(t, left, "1 not connected")
	for _, machine := range []string{"bob-sandbox", "carol-mac"} {
		chatEqual(t, machine+" appears once", strings.Count(left, machine), 1)
	}
	for _, agent := range []string{"claude-remote", "codex-space"} {
		chatEqual(t, agent+" stays out of the sidebar", strings.Contains(left, agent), false)
	}
}
