package chat_test

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

func footerRow(h *chatHarness) string {
	h.t.Helper()
	rows := strings.Split(h.m.View().Content, "\n")
	return rows[len(rows)-1]
}

// noticeShown checks the chat's own notice is on screen, under the
// messages (§5): wrapped or not, its words in order.
func noticeShown(h *chatHarness, notice string) {
	h.t.Helper()
	flat := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	v3Contains(h.t, flat(ansi.Strip(h.m.View().Content)), flat(notice))
}

func TestChatBoxFooterFramesDraftAtNormalSizes(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {40, 12}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			h := v3DisplayHarness(t, false)
			h.input(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			v2Type(h, "kept draft")
			rows := strings.Split(ansi.Strip(h.m.View().Content), "\n")
			chatEqual(t, "full frame height", len(rows), size[1])
			checkDraftFooterFrame(t, rows)
			v2FrameFits(t, h, size[0], size[1])
		})
	}
}

func checkDraftFooterFrame(t *testing.T, rows []string) {
	t.Helper()
	// §7: a rule, the to line, the text and the footer.
	bottom := len(rows)
	v3Contains(t, rows[bottom-1], "F1 help") // the agents count is the first part a narrow footer drops (§7)
	v3Contains(t, rows[bottom-2], "› kept draft")
	v3Contains(t, rows[bottom-3], "to everyone")
	if strings.Trim(strings.TrimSpace(rows[bottom-4]), "─") != "" {
		t.Fatalf("no rule above the to line: %q", rows)
	}
	if strings.Contains(rows[0], "agents online") {
		t.Fatal("agent count in the top line instead of the footer")
	}
}

func TestChatBoxFooterShowsRefusalInsteadOfKeyHints(t *testing.T) {
	h := v3DisplayHarness(t, false)
	h.input(tea.WindowSizeMsg{Width: 80, Height: 24})
	v2Command(h, "/ack #999")
	h.input(chatKey(tea.KeyEscape, 0))
	// §5: the refusal is a notice under the messages, the footer keeps its keys.
	noticeShown(h, h.m.State().Status)
	v3Contains(t, ansi.Strip(footerRow(h)), "Enter send")
	v3Contains(t, ansi.Strip(h.m.View().Content), "to everyone")
	v2FrameFits(t, h, 80, 24)

	h.input(tea.WindowSizeMsg{Width: 160, Height: 24})
	noticeShown(h, h.m.State().Status)
	if strings.Contains(ansi.Strip(footerRow(h)), h.m.State().Status) {
		t.Fatal("the refusal is in the footer, not under the messages")
	}
}

func TestChatBoxFooterKeepsAckWarningAndShortStatusVisible(t *testing.T) {
	h := newChatHarness(t, chat.Bounds{})
	h.input(tea.WindowSizeMsg{Width: 80, Height: 24})
	snapshot := h.take(protocol.TypeOperatorSnapshot)
	h.reply(snapshot, protocol.Message{Type: protocol.TypeOperatorSnapshot, Snapshot: &protocol.OperatorSnapshot{
		Watermark: protocol.Watermark{Epoch: "epoch", Revision: 1}, InboxPending: 12, InboxHeadSeq: 12,
	}})
	inbox, history := h.take(protocol.TypeOperatorReceive), h.take(protocol.TypeOperatorHistory)
	h.reply(inbox, chatInbox())
	h.reply(history, chatHistory())
	status := h.take(protocol.TypeOperatorInboxStatus)
	usage := bulkUsage(12)
	usage.HeadSeq = 12
	h.reply(status, protocol.Message{Type: protocol.TypeOperatorInboxStatus, Inbox: &usage})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v2Command(h, "/reply cancel")
	footer := footerRow(h)
	for _, text := range []string{"12 need ack", "/ack all", "12/16"} {
		v3Contains(t, ansi.Strip(footer), text)
	}
	noticeShown(h, "reply cancelled") // §5: under the messages
	formattingWarningStyle(t, v3StyleAt(t, footer, "12/16"))
	chatEqual(t, "rendering cannot acknowledge", len(h.m.State().QueuedAcks), 0)
	v2FrameFits(t, h, 80, 24)
}

func TestChatBoxTinyFramesKeepTranscriptAudienceDraftAndFooter(t *testing.T) {
	h := v3DisplayHarness(t, false)
	v2Type(h, "DRAFT")
	for _, size := range [][2]int{{80, 8}, {80, 6}, {80, 4}, {20, 4}} {
		h.input(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		frame := ansi.Strip(h.m.View().Content)
		for _, text := range []string{gutterBar, "to everyone", "DRAFT"} {
			v3Contains(t, frame, text)
		}
		v3Contains(t, ansi.Strip(footerRow(h)), "F1 help")
		v2FrameFits(t, h, size[0], size[1])
	}
}

func TestChatBoxPickerIsBelowInputAndAboveFooter(t *testing.T) {
	h := v3DisplayHarness(t, false)
	h.input(chatKey('k', tea.ModCtrl))
	rows := strings.Split(ansi.Strip(h.m.View().Content), "\n")
	bottom := composerCommandIndex(rows)
	picker := agentsPickerRow(rows)
	if bottom < 0 {
		t.Fatalf("command line is missing: %q", rows)
	}
	if picker <= bottom || picker >= len(rows)-1 {
		t.Fatalf("input, picker and footer order is wrong: %q", rows)
	}
	v3Contains(t, rows[len(rows)-1], "online")
	v2FrameFits(t, h, 120, 24)
}

// composerCommandIndex finds the command input below its instruction line.
func composerCommandIndex(rows []string) int {
	for i := 1; i < len(rows); i++ {
		if strings.HasPrefix(strings.TrimSpace(rows[i]), "/") && strings.Contains(rows[i-1], "Enter runs") { // a cell in (§7)
			return i
		}
	}
	return -1
}

func agentsPickerRow(rows []string) int {
	for i := len(rows) - 1; i >= 0; i-- {
		if strings.Contains(rows[i], "/agents") && strings.Contains(rows[i], "list agents") {
			return i
		}
	}
	return -1
}

func TestChatBoxFooterWheelDoesNotMoveDraftCursor(t *testing.T) {
	h := mouseHarness(t)
	draft := "row01\nrow02\nrow03\nrow04\nrow05\nrow06\nrow07\nrow08\nrow09"
	h.input(tea.PasteMsg{Content: draft})
	before := strings.Join(growthComposerRows(t, h), "\n")
	h.input(tea.MouseWheelMsg{X: 10, Y: 23, Button: tea.MouseWheelUp})
	chatEqual(t, "footer wheel scrolls transcript", h.m.State().ScrollOffset, 3)
	chatEqual(t, "footer wheel leaves composer viewport", strings.Join(growthComposerRows(t, h), "\n"), before)
	chatEqual(t, "footer wheel leaves draft", h.m.State().Draft, draft)
}
