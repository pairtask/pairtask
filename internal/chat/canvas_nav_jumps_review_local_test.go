package chat_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Designer amendment 2026-12-08: the narrow strip keeps the wide nav's
// numbers, even when hidden child rows leave gaps. A remote agent jump
// opens the machine conversation with its address prefix, never sends.
// canvasGoTo is Go to's list as shown, then closed: the numbers that
// Alt+N and /jump take are Go to's (the chat design, §3).
func canvasGoTo(h *chatHarness) string {
	h.t.Helper()
	h.input(chatKey('g', tea.ModCtrl))
	shown := goToPart(ansi.Strip(h.m.View().Content))
	if side := canvasSidebar(h); strings.Contains(side, "Go to") {
		shown = side // Go to takes the sidebar's place
	}
	h.input(chatKey(tea.KeyEscape, 0))
	return strings.Join(strings.Fields(shown), " ") // a row's notes wrap under it
}

// wideGoTo is Go to over the messages, where a row's notes have the
// pane's width: the sidebar is turned off for it and back on.
func wideGoTo(h *chatHarness) string {
	h.t.Helper()
	h.input(chatKey('b', tea.ModCtrl))
	defer h.input(chatKey('b', tea.ModCtrl))
	return canvasGoTo(h)
}

// goToPart is Go to over the messages: from its first line to the
// composer's rule.
func goToPart(frame string) string {
	_, rest, ok := strings.Cut(frame, "Go to ")
	if !ok {
		return frame
	}
	var rows []string
	notice := regexp.MustCompile(`^\s+\d\d:\d\d  `) // the chat's notice under it
	for _, row := range strings.Split(rest, "\n") {
		if r := strings.TrimSpace(row); r != "" && strings.Trim(r, "─") == "" || notice.MatchString(row) {
			break
		}
		rows = append(rows, row)
	}
	return "Go to " + strings.Join(rows, "\n")
}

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
	// The numbers are Go to's, the same at every width (the chat design, §3).
	wide := canvasGoTo(h)
	child := canvasJumpNumber(t, wide, "claude-remote")
	next := canvasJumpNumber(t, wide, "dave-laptop")
	if child >= next {
		t.Fatalf("direct peer's child must be numbered before the next peer: %d >= %d", child, next)
	}
	h.input(tea.WindowSizeMsg{Width: 90, Height: 40})
	narrow := canvasGoTo(h)
	for _, label := range []string{"pairtask-dev", "bob-sandbox", "claude-remote", "dave-laptop", "Engineering"} {
		chatEqual(t, "stable number for "+label, canvasJumpNumber(t, narrow, label), canvasJumpNumber(t, wide, label))
	}
	if strings.Contains(strings.Join(screenLines(h), "\n"), "1 All") {
		t.Fatal("the narrow frame still has the numbered strip (§8)")
	}
}
func TestCanvasNavAgentJumpPrefillsMachineConversation(t *testing.T) {
	h := canvasNavChat(t, 160, []string{"claude-1", "codex-1"})
	jump := canvasJumpNumber(t, canvasGoTo(h), "claude-remote")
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
