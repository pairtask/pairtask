package chat_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

// The sidebar (the operator, 2026-12-07: "sidebar"): the conversations in
// a column on the left, grouped, the open one marked; on from 100 columns,
// Ctrl+B turns it off and on and the choice is kept.

// sidebarChat is a chat with two agents and a paired machine, the sidebar
// wanted, at width × 30; changed records each Ctrl+B choice.
func sidebarChat(t *testing.T, width int, changed *[]bool) *chatHarness {
	t.Helper()
	h := newChatHarnessWith(t, chat.Bounds{}, protocol.SessionCapabilities, func(o *chat.Options) {
		o.Sidebar = true
		o.SidebarChanged = func(on bool) { *changed = append(*changed, on) }
	})
	h.input(tea.WindowSizeMsg{Width: width, Height: 30})
	req := h.take(protocol.TypeOperatorSnapshot)
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorSnapshot, Snapshot: &protocol.OperatorSnapshot{
		Watermark: protocol.Watermark{Epoch: "epoch", Revision: 1},
		Agents:    []protocol.AgentPresence{{AgentID: "codex-1", ProtocolVersion: protocol.Version}, {AgentID: "claude-1", ProtocolVersion: protocol.Version}}, AgentsTotal: 2,
	}})
	inbox, history := h.take(protocol.TypeOperatorReceive), h.take(protocol.TypeOperatorHistory)
	h.reply(inbox, chatInbox())
	h.reply(history, chatHistory())
	row := contactChatRow("sha256:"+strings.Repeat("2", 64), "bob-sandbox", true)
	row.EstablishedAt = time.Now()
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v2Command(h, "/pair status")
	h.reply(pairingChatRequest(h, "status"), contactChatReply(row))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(chatKey(tea.KeyEscape, 0))
	return h
}

func screenLines(h *chatHarness) []string {
	return strings.Split(ansi.Strip(h.m.View().Content), "\n")
}

func TestSidebarListsConversationsByGroupAtWideTerminals(t *testing.T) {
	var changed []bool
	h := sidebarChat(t, 120, &changed)
	side := sidebarColumn(screenLines(h))
	for _, want := range []string{"▸ All", " ⇄ MACHINES", "  bob-sandbox · 2222", " AGENTS", "  codex-1", "  claude-1"} {
		if !slices.ContainsFunc(side, func(s string) bool { return strings.HasPrefix(s, want) }) {
			t.Fatalf("sidebar lacks %q:\n%s", want, strings.Join(side, "\n"))
		}
	}
	if slices.Index(side, " ⇄ MACHINES") > slices.Index(side, " AGENTS") {
		t.Fatal("machines aren't listed before agents")
	}
	requireSidebarFrame(t, screenLines(h), 120)
	// Tab moves the selection; the sidebar marks it.
	h.input(chatKey(tea.KeyTab, 0))
	marked := slices.IndexFunc(screenLines(h), func(l string) bool { return strings.HasPrefix(l, "▸ ") })
	if marked < 0 || strings.HasPrefix(screenLines(h)[marked], "▸ All") {
		t.Fatal("Tab didn't move the sidebar's mark")
	}
}

// sidebarColumn is each line's first 23 cells, the sidebar, trimmed.
func sidebarColumn(lines []string) []string {
	side := make([]string, 0, len(lines))
	for _, l := range lines {
		side = append(side, strings.TrimRight(ansi.Truncate(l, 23, ""), " "))
	}
	return side
}

// requireSidebarFrame: every row fits the terminal and carries the
// sidebar's rule, and no tab bar shows beside it.
func requireSidebarFrame(t *testing.T, lines []string, width int) {
	t.Helper()
	for _, l := range lines {
		if ansi.StringWidth(l) > width || !strings.Contains(l, "│") {
			t.Fatalf("a row overflows or lacks the sidebar's rule: %q", l)
		}
	}
	if strings.Contains(strings.Join(lines, "\n"), "1 All") {
		t.Fatal("the tab bar shows beside the sidebar")
	}
}

func TestCtrlBTurnsTheSidebarOffAndOnAndKeepsTheChoice(t *testing.T) {
	var changed []bool
	h := sidebarChat(t, 120, &changed)
	h.input(chatKey('b', tea.ModCtrl))
	off := strings.Join(screenLines(h), "\n")
	if strings.Contains(off, "│") && strings.Contains(off, " AGENTS") {
		t.Fatal("Ctrl+B left the sidebar on")
	}
	if !strings.Contains(off, "1 All") {
		t.Fatal("the tab bar didn't come back")
	}
	h.input(chatKey('b', tea.ModCtrl))
	if !strings.Contains(strings.Join(screenLines(h), "\n"), " AGENTS") {
		t.Fatal("Ctrl+B didn't bring the sidebar back")
	}
	chatEqual(t, "each choice is kept", slices.Equal(changed, []bool{false, true}), true)
}

func TestTheSidebarGivesWayOnANarrowTerminal(t *testing.T) {
	var changed []bool
	h := sidebarChat(t, 90, &changed)
	screen := strings.Join(screenLines(h), "\n")
	if strings.Contains(screen, " AGENTS") {
		t.Fatal("the sidebar shows below 100 columns")
	}
	v3Contains(t, screen, "1 All")
	h.input(tea.WindowSizeMsg{Width: 120, Height: 30})
	v3Contains(t, strings.Join(screenLines(h), "\n"), " AGENTS")
}
