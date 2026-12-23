package chat_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

func designChromeRows(h *chatHarness) []string {
	return strings.Split(ansi.Strip(h.m.View().Content), "\n")
}

func designChromeBefore(rows []string, marker string) []string {
	for i, row := range rows {
		if strings.Contains(row, marker) {
			return rows[:i]
		}
	}
	return nil
}

func TestChatDesignTopLineNamesOpenConversation(t *testing.T) {
	contact := contactChatRow(bobKey, "bob-sandbox", true)
	contact.State = "connected"
	for _, tc := range []struct {
		name, title, action string
		open                func(*testing.T) *chatHarness
	}{
		{"room", "# alpha", "/rooms", func(t *testing.T) *chatHarness { return roomAckHarness(t, true) }},
		{"machine", "bob-sandbox", "/info", func(t *testing.T) *chatHarness {
			return workspaceIdentityHarness(t, contact, designContactRow())
		}},
		{"all", "All", "", func(t *testing.T) *chatHarness { return designChromeOnline(t) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := tc.open(t)
			h.input(tea.WindowSizeMsg{Width: 160, Height: 46})
			rows := designChromeRows(h)
			designChromeCheckTitle(t, rows, tc.title, tc.action)
			v2FrameFits(t, h, 160, 46)
		})
	}
}

// designChromeHasAction: the command ends the top line, or, without the
// sidebar, comes before Go to's cue at the right (§8).
func designChromeHasAction(head, action string) bool {
	return strings.HasSuffix(head, action) || strings.Contains(head, action+"   ")
}

func designChromeCheckTitle(t *testing.T, rows []string, title, action string) {
	t.Helper()
	head := strings.TrimSpace(rows[0])
	if !strings.HasPrefix(head, title) {
		t.Errorf("top line = %q, want title %q", head, title)
	}
	if action != "" && !designChromeHasAction(head, action) {
		t.Errorf("top line = %q, want action %q", head, action)
	}
	if strings.Contains(strings.Join(rows, "\n"), "pairtask operator chat") {
		t.Error("old app title is still in the pane")
	}
}

func TestChatDesignComposerAndFooterKeepTheScopeAndDraft(t *testing.T) {
	h := designChromeOnline(t)
	const draft = "CHROMEDRAFT keep this text"
	v2Type(h, draft)
	for _, width := range []int{80, 110, 160} {
		h.input(tea.WindowSizeMsg{Width: width, Height: 34})
		rows := designChromeRows(h)
		designChromeCheckComposer(t, rows, draft, width)
		designChromeCheckFooter(t, rows[len(rows)-1], width)
		v2FrameFits(t, h, width, 34)
	}
	if h.m.State().Draft != draft || h.m.State().Intent != nil {
		t.Fatal("composer redraw changed or sent the draft")
	}
}

func designChromeCheckComposer(t *testing.T, rows []string, draft string, width int) {
	t.Helper()
	before := designChromeBefore(rows, draft)
	if len(before) < 2 {
		t.Fatalf("%d: draft not visible", width)
	}
	to := strings.TrimSpace(before[len(before)-1])
	rule := strings.TrimSpace(before[len(before)-2])
	if to != "to everyone · 2 agents online" {
		t.Errorf("%d: audience = %q", width, to)
	}
	if rule == "" || strings.Trim(rule, "─") != "" {
		t.Errorf("%d: want an unlabelled rule before the audience, got %q", width, rule)
	}
}

func designChromeCheckFooter(t *testing.T, footer string, width int) {
	t.Helper()
	if !strings.Contains(footer, "2 agents online") {
		t.Errorf("%d: footer omitted the online count: %q", width, footer)
	}
	for _, old := range []string{"connected", "unread 0", "inbox 0"} {
		if strings.Contains(footer, old) {
			t.Errorf("%d: legacy status %q remains in the footer %q", width, old, footer)
		}
	}
	if width == 160 && !strings.Contains(footer, "Enter send · / commands · F1 help") {
		t.Error("wide footer omitted its keyboard guidance")
	}
}

func TestChatDesignBlockedDraftExplainsWhyInTheAudienceLine(t *testing.T) {
	h := designChromeOnline(t)
	h.input(tea.WindowSizeMsg{Width: 160, Height: 46})
	v2Type(h, "@all @codex-1 impossible audience")
	rows := designChromeRows(h)
	before := designChromeBefore(rows, "impossible audience")
	if len(before) == 0 {
		t.Fatalf("no audience line above the draft:\n%s", strings.Join(rows, "\n"))
	}
	audience := before[len(before)-1]
	if !strings.Contains(audience, "@all can't be combined with other mentions") || strings.Contains(audience, "to everyone") {
		t.Fatalf("the reason does not replace the audience above the draft: %q", audience)
	}
	if h.m.State().Intent != nil || h.m.State().InFlight != 0 {
		t.Fatal("preview attempted to send an invalid draft")
	}
}

func designChromeOnline(t *testing.T) *chatHarness {
	t.Helper()
	h := newChatHarness(t, chat.Bounds{})
	h.input(tea.WindowSizeMsg{Width: 160, Height: 46})
	h.reply(h.take(protocol.TypeOperatorSnapshot), protocol.Message{Type: protocol.TypeOperatorSnapshot, Snapshot: &protocol.OperatorSnapshot{
		Watermark: protocol.Watermark{Epoch: "epoch", Revision: 1},
		Agents:    []protocol.AgentPresence{{AgentID: "claude-1", SessionID: "one", ProtocolVersion: protocol.Version}, {AgentID: "codex-1", SessionID: "two", ProtocolVersion: protocol.Version}}, AgentsTotal: 2,
	}})
	inbox, history := h.take(protocol.TypeOperatorReceive), h.take(protocol.TypeOperatorHistory)
	h.reply(inbox, chatInbox())
	h.reply(history, chatHistory())
	h.await(func() bool { return h.m.State().InFlight == 0 })
	return h
}
