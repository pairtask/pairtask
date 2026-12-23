package chat_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

// The sidebar (the operator, 2026-12-07: "sidebar"; the home desktop's
// nav frames, 2026-12-08): the nav in a column on the left, under its
// headings, the open one on the selection band; on from 100 columns,
// Ctrl+B turns it off and on and the choice is kept.

// sidebarChat is a chat with two agents and a paired machine, the sidebar
// wanted, at width × 30; changed records each Ctrl+B choice.
func sidebarChat(t *testing.T, width int, changed *[]bool) *chatHarness {
	t.Helper()
	return sidebarChatWith(t, width, changed, []string{"codex-1", "claude-1"})
}

// sidebarChatWith is sidebarChat with these agents online and this history.
func sidebarChatWith(t *testing.T, width int, changed *[]bool, agents []string, history ...protocol.Message) *chatHarness {
	t.Helper()
	var online []protocol.AgentPresence
	for _, id := range agents {
		online = append(online, protocol.AgentPresence{AgentID: id, ProtocolVersion: protocol.Version})
	}
	h := newChatHarnessWith(t, chat.Bounds{}, protocol.SessionCapabilities, func(o *chat.Options) {
		o.Sidebar = true
		o.SidebarChanged = func(on bool) { *changed = append(*changed, on) }
	})
	h.input(tea.WindowSizeMsg{Width: width, Height: 30})
	req := h.take(protocol.TypeOperatorSnapshot)
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorSnapshot, Snapshot: &protocol.OperatorSnapshot{
		Watermark: protocol.Watermark{Epoch: "epoch", Revision: 1},
		Agents:    online, AgentsTotal: len(online),
	}})
	inbox, page := h.take(protocol.TypeOperatorReceive), h.take(protocol.TypeOperatorHistory)
	h.reply(inbox, chatInbox())
	h.reply(page, chatHistory(history...))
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
	// The chat design (§2): no numbers, sections in sentence case.
	for _, want := range []string{"   All", " Agents", " ● codex-1", " ● claude-1", " Machines", " ● bob-sandbox"} {
		if !slices.ContainsFunc(side, func(s string) bool { return strings.HasPrefix(s, want) }) {
			t.Fatalf("sidebar lacks %q:\n%s", want, strings.Join(side, "\n"))
		}
	}
	here := slices.IndexFunc(side, func(s string) bool { return strings.HasPrefix(s, " Agents") })
	if here > slices.IndexFunc(side, func(s string) bool { return strings.HasPrefix(s, " Machines") }) {
		t.Fatal("this machine's agents aren't listed before the machines")
	}
	if slices.ContainsFunc(side, func(s string) bool { return strings.Contains(s, "· 2222") }) {
		t.Fatal("a machine's key shows in the nav")
	}
	requireSidebarFrame(t, screenLines(h), 120)
	// Tab moves the selection, along the bar's order as before.
	h.input(chatKey(tea.KeyTab, 0))
	chatEqual(t, "Tab selected", h.m.State().Selected, "codex-1")
}

// sidebarColumn is each line's sidebar, left of its rule, trimmed.
func sidebarColumn(lines []string) []string {
	side := make([]string, 0, len(lines))
	for _, l := range lines {
		left, _, _ := strings.Cut(l, "│")
		side = append(side, strings.TrimRight(left, " "))
	}
	return side
}

// requireSidebarFrame: every row fits the terminal and carries the
// sidebar's rule, and no tab bar shows beside it.
func requireSidebarFrame(t *testing.T, lines []string, width int) {
	t.Helper()
	for _, l := range lines {
		requireSidebarRow(t, l, width)
	}
}

// requireSidebarRow: the row fits, carries the rule, and holds no tab bar
// beside the sidebar.
func requireSidebarRow(t *testing.T, l string, width int) {
	t.Helper()
	if ansi.StringWidth(l) > width || !strings.Contains(l, "│") {
		t.Fatalf("a row overflows or lacks the sidebar's rule: %q", l)
	}
	if strings.Contains(ansi.Cut(l, 44, width), "1 All") {
		t.Fatalf("the tab bar shows beside the sidebar: %q", l)
	}
}

func TestCtrlBTurnsTheSidebarOffAndOnAndKeepsTheChoice(t *testing.T) {
	var changed []bool
	h := sidebarChat(t, 120, &changed)
	h.input(chatKey('b', tea.ModCtrl))
	off := strings.Join(screenLines(h), "\n")
	if strings.Contains(off, "│") && strings.Contains(off, " Agents") {
		t.Fatal("Ctrl+B left the sidebar on")
	}
	if !strings.Contains(off, "Ctrl+G go to") { // no strip; the top line points to Go to (§8)
		t.Fatal("the narrow top line doesn't point to Go to")
	}
	h.input(chatKey('b', tea.ModCtrl))
	if !strings.Contains(strings.Join(screenLines(h), "\n"), " Agents") {
		t.Fatal("Ctrl+B didn't bring the sidebar back")
	}
	chatEqual(t, "each choice is kept", slices.Equal(changed, []bool{false, true}), true)
}

func TestTheSidebarGivesWayOnANarrowTerminal(t *testing.T) {
	var changed []bool
	h := sidebarChat(t, 90, &changed)
	screen := strings.Join(screenLines(h), "\n")
	if strings.Contains(screen, " Agents\n") {
		t.Fatal("the sidebar shows below 100 columns")
	}
	v3Contains(t, screen, "Ctrl+G go to")
	h.input(tea.WindowSizeMsg{Width: 120, Height: 30})
	v3Contains(t, strings.Join(screenLines(h), "\n"), " Agents")
}

// The wheel over the sidebar scrolls nothing; beside it, the transcript.
func TestReviewSidebarWheelDoesNotScrollConversationUnderSidebar(t *testing.T) {
	var changed, history = []bool{}, []protocol.Message{}
	for i := 40; i >= 1; i-- {
		history = append(history, chatIncoming(fmt.Sprintf("wheel-%02d", i), uint64(i)))
	}
	h := sidebarChatWith(t, 120, &changed, []string{"codex-1"}, history...)
	h.input(tea.MouseWheelMsg{X: 5, Y: 5, Button: tea.MouseWheelUp})
	chatEqual(t, "the wheel over the sidebar", h.m.State().ScrollOffset, 0)
	h.input(tea.MouseWheelMsg{X: 60, Y: 5, Button: tea.MouseWheelUp})
	chatEqual(t, "the wheel beside it", h.m.State().ScrollOffset, 3)
}

// Agents named like a space or a room are this machine's agents.
func TestReviewSidebarUsesActualConversationKinds(t *testing.T) {
	var changed []bool
	h := sidebarChatWith(t, 120, &changed, []string{"space:agent", "#agent"})
	side := sidebarColumn(screenLines(h))
	for _, heading := range []string{" Spaces", " Rooms"} {
		if slices.Contains(side, heading) {
			t.Fatalf("an agent was put under %q:\n%s", heading, strings.Join(side, "\n"))
		}
	}
	agents := slices.IndexFunc(side, func(s string) bool { return strings.HasPrefix(s, " Agents") })
	if agents < 0 {
		t.Fatalf("no Agents heading:\n%s", strings.Join(side, "\n"))
	}
	for _, id := range []string{"space:agent", "#agent"} {
		if !slices.ContainsFunc(side[agents:], func(s string) bool { return strings.Contains(s, id) }) {
			t.Fatalf("%s isn't under Agents:\n%s", id, strings.Join(side, "\n"))
		}
	}
}

// A conversation closed with /close is summed up, as the bar does.
func TestReviewSidebarKeepsHiddenUnreadSummary(t *testing.T) {
	var changed []bool
	h := sidebarChat(t, 120, &changed)
	conversationOpen(h, "codex-1")
	v2Command(h, "/close")
	side := strings.Join(sidebarColumn(screenLines(h)), "\n")
	v3Contains(t, side, "1 hidden · 0 unread")
	if strings.Contains(side, "codex-1") {
		t.Fatalf("a closed conversation is still listed:\n%s", side)
	}
}

// Crowded, the sidebar still ends with the closed conversations' summary,
// and "+N more" counts conversations, not headings.
func TestReviewSidebarHiddenSummaryRemainsVisibleWhenManyTabsOverflow(t *testing.T) {
	var changed []bool
	agents := make([]string, 25)
	for i := range agents {
		agents[i] = fmt.Sprintf("agent-%02d", i+1)
	}
	h := sidebarChatWith(t, 120, &changed, agents)
	conversationOpen(h, "agent-25")
	v2Command(h, "/close")
	h.input(chatKey('1', tea.ModAlt))
	h.input(tea.WindowSizeMsg{Width: 120, Height: 15})
	side := sidebarColumn(screenLines(h))
	v3Contains(t, strings.Join(side, "\n"), "1 hidden · 0 unread")
	more := slices.IndexFunc(side, func(s string) bool { return strings.HasSuffix(s, " more") })
	if more < 0 {
		t.Fatalf("no +N more:\n%s", strings.Join(side, "\n"))
	}
	listed := 0
	for _, s := range side[:more] {
		if isConversationRow(s) {
			listed++
		}
	}
	// All and 24 open agents are 25 conversations; the machine, not
	// connected, is folded (§2) and is no row of its own.
	chatEqual(t, "+N more counts the conversations not shown", strings.TrimSpace(side[more]), fmt.Sprintf("+%d more", 25-listed))
}

// Only a machine's or a space's name drops its heading's prefix.
func TestReviewSidebarKeepsAgentNamesWhole(t *testing.T) {
	var changed []bool
	h := sidebarChatWith(t, 120, &changed, []string{"⇄ x"})
	v3Contains(t, strings.Join(sidebarColumn(screenLines(h)), "\n"), "⇄ x")
}

// isConversationRow: a sidebar row naming one of sidebarChat's conversations.
func isConversationRow(s string) bool {
	return slices.ContainsFunc([]string{"agent-", "bob-sandbox", "All"}, func(name string) bool { return strings.Contains(s, name) })
}

// tabToContact presses Tab until the paired machine's conversation is
// open: Tab follows the nav as drawn, where this machine's agents come
// before the direct peers.
func tabToContact(h *chatHarness, key string) {
	h.t.Helper()
	for range len(h.m.State().Conversations) + 1 {
		h.input(chatKey(tea.KeyTab, 0))
		for _, v := range h.m.State().Conversations {
			if v.Contact == key && v.Selected {
				return
			}
		}
	}
	h.t.Fatalf("Tab never reached %s", key)
}
