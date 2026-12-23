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
		h.input(chatKey('g', tea.ModCtrl))
		view := ansi.Strip(h.m.View().Content)
		if !strings.Contains(view, "Go to ") || !strings.Contains(view, "codex-space") {
			t.Errorf("%d: Go to lacks its heading or the shared remote agent", width)
			continue
		}
		v2Type(h, "CoDeX-SpAcE")
		filtered := ansi.Strip(h.m.View().Content)
		if !strings.Contains(filtered, "codex-space") || strings.Contains(filtered, "Nothing called") {
			t.Error("case-insensitive lookup missed a shared remote agent")
		}
		v2Type(h, "-no-such-agent")
		if !strings.Contains(ansi.Strip(h.m.View().Content), "Nothing called") {
			t.Error("Go to did not explain the empty result")
		}
		if h.m.State().Intent != nil {
			t.Error("Go to sent a message")
		}
		h.input(chatKey(tea.KeyEscape, 0))
		if !h.m.State().SelectedAll || h.m.State().Draft != draft {
			t.Errorf("%d: Escape changed the selected conversation or draft", width)
		}
		v2FrameFits(t, h, width, 34)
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
	if canvasSelectedNavKey(h) != bobKey || h.m.State().Draft != "@claude-remote " || h.m.State().Intent != nil {
		t.Fatalf("direct search did not open and pre-address the machine: %+v", h.m.State().Audience)
	}

	byNumber := canvasNavChat(t, 160, []string{"claude-1", "codex-1"})
	v2Command(byNumber, fmt.Sprintf("/jump %d", number))
	if canvasSelectedNavKey(byNumber) != bobKey || byNumber.m.State().Draft != "@claude-remote " || byNumber.m.State().Intent != nil {
		t.Fatal("/jump and Go to disagreed on the remote agent's number")
	}
}

func TestChatDesignClosedMachineRollupKeepsUnpairedNamesOut(t *testing.T) {
	h := canvasNavChat(t, 160, []string{"claude-1", "codex-1"})
	left := canvasSidebar(h)
	cut := strings.Split(left, "\n")
	// The border cell is outside the contents returned by canvasSidebar.
	// Use a complete model row to check its position without padding loss.
	full := strings.Split(ansi.Strip(h.m.View().Content), "\n")
	rule, _, ok := strings.Cut(full[0], "│")
	if !ok || ansi.StringWidth(rule) != 31 {
		t.Errorf("sidebar default is not 32 cells including its rule: first row %q", full[0])
	}
	if strings.Contains(left, "dave-laptop") || !strings.Contains(left, "1 not connected") {
		t.Errorf("unpaired machine was not tucked into the closed rollup: %q", cut)
	}
	if strings.Count(left, "bob-sandbox") != 1 || strings.Count(left, "carol-mac") != 1 {
		t.Errorf("connected machines are missing or duplicated: %q", cut)
	}
	if strings.Contains(left, "claude-remote") || strings.Contains(left, "codex-space") {
		t.Error("remote agents are shown as nested sidebar rows")
	}
}
