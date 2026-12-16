package chat_test

import (
	tea "charm.land/bubbletea/v2"
	"encoding/json"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
	"strings"
	"testing"
)

func gutterReviewRoom(t *testing.T, width int, text string) *chatHarness {
	t.Helper()
	h := newChatHarness(t, chat.Bounds{})
	h.input(tea.WindowSizeMsg{Width: width, Height: 40})
	h.reply(h.take(protocol.TypeOperatorSnapshot), roomChatJSON(t, `{"type":"operator_snapshot","snapshot":{"watermark":{"epoch":"epoch","revision":1},"rooms":[{"id":"alpha","members":["author"]}],"rooms_total":1}}`))
	inbox, history := h.take(protocol.TypeOperatorReceive), h.take(protocol.TypeOperatorHistory)
	msg := roomChatScope(t, publicChatMessage("first", 1), "alpha")
	msg.Payload, _ = json.Marshal(map[string]string{"text": text})
	h.reply(history, chatHistory())
	h.reply(inbox, chatInbox(msg, roomChatScope(t, publicChatMessage("second", 2), "alpha")))
	receipt := h.take(protocol.TypeOperatorReceived)
	h.reply(receipt, chatReceipt(receipt.MessageIDs...))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	roomChatOpen(h, "alpha")
	return h
}

func gutterReviewDrag(t *testing.T, h *chatHarness, y, end int) string {
	t.Helper()
	x, _ := navTextCell(t, h, "lastXYZ")
	x += len("lastXYZ")
	h.input(tea.MouseClickMsg{X: 0, Y: y, Button: tea.MouseLeft})
	h.input(tea.MouseMotionMsg{X: x, Y: end, Button: tea.MouseLeft})
	return readSelectionClipboard(t, h.update(tea.MouseReleaseMsg{X: x, Y: end, Button: tea.MouseLeft}))
}

func gutterReviewCheck(t *testing.T, h *chatHarness, want string, needed bool) {
	t.Helper()
	_, y := navTextCell(t, h, "firstXYZ")
	_, end := navTextCell(t, h, "lastXYZ")
	rows := strings.Split(ansi.Strip(h.m.View().Content), "\n")
	for _, row := range rows[y-1 : end+1] {
		if strings.HasPrefix(row, "▌") != needed {
			t.Errorf("want gutter %t on %q", needed, row)
		}
	}
	_, other := navTextCell(t, h, "body second")
	if !strings.HasPrefix(rows[other], "▌") {
		t.Errorf("untouched entry lost bar")
	}
	if got := gutterReviewDrag(t, h, y, end); got != want {
		t.Errorf("body copied %q, want %q", got, want)
	}
	checkGutterHeaderCopy(t, gutterReviewDrag(t, h, y-1, end), want)
}

func checkGutterHeaderCopy(t *testing.T, got, want string) {
	t.Helper()
	if strings.Contains(got, "▌") {
		t.Errorf("copied gutter in %q", got)
	}
	if !strings.Contains(got, "author") {
		t.Errorf("missing header author in %q", got)
	}
	if !strings.HasSuffix(got, "\n"+want) {
		t.Errorf("header selection changed body in %q", got)
	}
}

func TestRoomGutterReview(t *testing.T) {
	for _, width := range []int{80, 120, 200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			text := "firstXYZ " + strings.Repeat("台北 abc ", 32) + "next\n\nlastXYZ"
			h := gutterReviewRoom(t, width, text)
			gutterReviewCheck(t, h, text, true)
			v2Command(h, "/ack #1")
			ack := h.take(protocol.TypeOperatorAck)
			gutterReviewCheck(t, h, text, false)
			h.reply(ack, protocol.Message{Type: protocol.TypeAck, MessageID: "first", Stage: protocol.StageAgentAcknowledged})
			h.await(func() bool { return h.m.State().Entries[0].OperatorStage == protocol.StageAgentAcknowledged })
			gutterReviewCheck(t, h, text, false)
		})
	}
}
