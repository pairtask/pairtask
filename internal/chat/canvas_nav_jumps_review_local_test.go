package chat_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// Designer amendment 2026-12-08: the narrow strip keeps the wide nav's
// numbers, even when hidden child rows leave gaps. A remote agent jump
// opens the machine conversation with its address prefix, never sends.
func canvasJumpNumber(t *testing.T, text, label string) int {
	t.Helper()
	pattern := `(?:^|\s|▸)(\d+)\s+(?:[●○◐◇#·]\s*)?` + regexp.QuoteMeta(label) + `(?:\s|$)`
	match := regexp.MustCompile(pattern).FindStringSubmatch(text)
	if len(match) < 2 {
		t.Fatalf("missing numbered item %q:\n%s", label, text)
	}
	number, err := strconv.Atoi(match[1])
	if err != nil {
		t.Fatal(err)
	}
	return number
}
func TestCanvasNavNarrowKeepsWideJumpNumbers(t *testing.T) {
	h := canvasNavChat(t, 160, []string{"claude-1", "codex-1"})
	wide := canvasSidebar(h)
	child := canvasJumpNumber(t, wide, "claude-remote")
	next := canvasJumpNumber(t, wide, "dave-laptop")
	if child >= next {
		t.Fatalf("direct peer's child must be numbered before the next peer: %d >= %d", child, next)
	}
	h.input(tea.WindowSizeMsg{Width: 90, Height: 40})
	narrow := strings.Join(screenLines(h), "\n")
	for _, label := range []string{"pairtask-dev", "bob-sandbox", "dave-laptop", "Engineering"} {
		chatEqual(t, "stable number for "+label, canvasJumpNumber(t, narrow, label), canvasJumpNumber(t, wide, label))
	}
	if strings.Contains(narrow, "claude-remote") {
		t.Fatal("remote agent row appears in the narrow strip")
	}
}
func TestCanvasNavAgentJumpPrefillsMachineConversation(t *testing.T) {
	h := canvasNavChat(t, 160, []string{"claude-1", "codex-1"})
	jump := canvasJumpNumber(t, canvasSidebar(h), "claude-remote")
	if jump < 1 || jump > 9 {
		t.Fatalf("fixture needs single-digit jump, got %d", jump)
	}
	h.input(chatKey(rune('0'+jump), tea.ModAlt))
	state := h.m.State()
	chatEqual(t, "agent jump fills address, not a message", state.Draft, "@claude-remote ")
	chatEqual(t, "agent jump sends nothing", state.Intent, nil)
	for _, c := range state.Conversations {
		if c.Selected {
			chatEqual(t, "machine conversation selected", c.Contact, bobKey)
			return
		}
	}
	t.Fatal("no selected machine conversation")
}
