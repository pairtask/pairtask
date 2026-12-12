package chat_test

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestMouseSelectionCopiesLogicalLineBreaks(t *testing.T) {
	const first = "first-visible-word"
	const last = "author-ends-here"
	words := first + " then other words continue through a soft wrap without adding a line break to the text"
	longWord := "part-" + strings.Repeat("qwerty", 19)
	want := strings.Join([]string{words, "", "", longWord, last}, "\n")
	msg := chatIncoming("soft-wrap-selection", 7)
	msg.Payload, _ = json.Marshal(map[string]string{"text": want})
	var changed []bool
	h := sidebarChatWith(t, 88, &changed, []string{"codex-1", "claude-1"}, msg)
	chatEqual(t, "only the author's line breaks are copied", copyAcrossWrappedRows(t, h, first, last), want)
}

func TestMouseSelectionJoinsWrappedContactStatus(t *testing.T) {
	const from, to = "delivery-detail", "detail-ends"
	want := from + " explains what happened during the earlier delivery and why the recipient could not confirm it in time " + to
	h, c := pauseChatHarness(t, false, true)
	h.input(tea.WindowSizeMsg{Width: 76, Height: 30})
	h.input(chatKey(tea.KeyEscape, 0))
	h.input(chatKey(tea.KeyTab, 0))
	req := h.take(protocol.TypeOperatorContact)
	row := protocol.ContactMessageView{
		ID: "status-wrap", Cursor: 1, PairingEpoch: c.PairingEpoch,
		Direction: "out", State: "refused", Text: "Message body", RefusalReason: want,
	}
	h.reply(req, contactMessagesPage(c.IdentityKey, row))
	h.await(func() bool { return h.m.State().InFlight == 0 })

	chatEqual(t, "status keeps its logical line", copyAcrossWrappedRows(t, h, from, to), want)
}

func copyAcrossWrappedRows(t *testing.T, h *chatHarness, first, last string) string {
	t.Helper()
	startX, startY := navTextCell(t, h, first)
	endX, endY := navTextCell(t, h, last)
	if endY <= startY {
		t.Fatal("fixture did not wrap its text")
	}
	endX += ansi.StringWidth(last)
	h.input(tea.MouseClickMsg{X: startX, Y: startY, Button: tea.MouseLeft})
	h.input(tea.MouseMotionMsg{X: endX, Y: endY, Button: tea.MouseLeft})
	return readSelectionClipboard(t, h.update(tea.MouseReleaseMsg{X: endX, Y: endY, Button: tea.MouseLeft}))
}
