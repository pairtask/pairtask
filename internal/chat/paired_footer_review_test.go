package chat_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestPairedGutterReviewExpiredFooter(t *testing.T) {
	row := protocol.ContactMessageView{ID: "expired-private", Direction: "out", State: "expired", Cursor: 12, Text: "previous message"}
	h := privateGutterHarness(t, 58, row)
	view := ansi.Strip(h.m.View().Content)
	if !strings.Contains(view, "unconfirmed") {
		t.Errorf("missing final word of delivery status:\n%s", view)
	}
}

func TestPairedGutterReviewResize(t *testing.T) {
	row := ackContactRow(900, "needs_ack")
	row.Text = "firstXYZ " + strings.Repeat("台北 abc ", 18) + "end\nlastXYZ"
	h := privateGutterHarness(t, 200, row)
	for _, width := range []int{200, 60, 120, 80, 200} {
		h.input(tea.WindowSizeMsg{Width: width, Height: 36})
		if got := copyAcrossWrappedRows(t, h, "firstXYZ", "lastXYZ"); got != row.Text {
			t.Errorf("%d: copied %q", width, got)
		}
	}
}
