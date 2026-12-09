package chat_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func navDividerColumn(t *testing.T, h *chatHarness) int {
	t.Helper()
	col := -1
	for _, row := range screenLines(h) {
		left, _, ok := strings.Cut(row, "│")
		if !ok {
			t.Fatalf("missing divider: %q", row)
		}
		at := ansi.StringWidth(left)
		if col < 0 {
			col = at
		}
		chatEqual(t, "fixed divider on every row", at, col)
	}
	return col
}
func TestNavDividerDragResizesBothPanes(t *testing.T) {
	var changed []bool
	h := sidebarChat(t, 160, &changed)
	start := navDividerColumn(t, h)
	target := start + 12
	h.input(tea.MouseClickMsg{X: start, Y: 5, Button: tea.MouseLeft})
	h.input(tea.MouseMotionMsg{X: target, Y: 5, Button: tea.MouseLeft})
	h.input(tea.MouseReleaseMsg{X: target, Y: 5, Button: tea.MouseLeft})
	chatEqual(t, "dragged divider column", navDividerColumn(t, h), target)
	v2FrameFits(t, h, 160, 30)
	chatEqual(t, "drag doesn't type", h.m.State().Draft, "")
	chatEqual(t, "drag doesn't send", h.m.State().Intent, nil)
}

func navTextCell(t *testing.T, h *chatHarness, text string) (int, int) {
	t.Helper()
	for y, row := range screenLines(h) {
		if at := strings.Index(row, text); at >= 0 {
			return ansi.StringWidth(row[:at]), y
		}
	}
	t.Fatalf("text %q absent", text)
	return 0, 0
}

func TestNavTranscriptSelectionDoesNotHighlightSidebar(t *testing.T) {
	var changed []bool
	msg := chatIncoming("selectable", 7)
	msg.Payload, _ = json.Marshal(map[string]string{"text": "alpha selection first\nbeta selection second"})
	h := sidebarChatWith(t, 160, &changed, []string{"codex-1", "claude-1"}, msg)
	// The fixture opens All after the pairing panel closes.
	x, y := navTextCell(t, h, "alpha selection first")
	_, endY := navTextCell(t, h, "beta selection second")
	before := strings.Split(h.m.View().Content, "\n")
	divider := navDividerColumn(t, h)
	h.input(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	// Drag across the next row into the nav; the app must clamp to the
	// transcript rather than highlighting or collecting left-hand cells.
	h.input(tea.MouseMotionMsg{X: 2, Y: endY, Button: tea.MouseLeft})
	after := strings.Split(h.m.View().Content, "\n")
	first := v3StyledRow(before[y]).CellAt(x, 0).Style
	selected := v3StyledRow(after[y]).CellAt(x, 0).Style
	if reflect.DeepEqual(first, selected) {
		t.Fatal("drag did not highlight transcript text")
	}
	for row := y; row <= endY; row++ {
		a, b := v3StyledRow(before[row]), v3StyledRow(after[row])
		for col := 0; col <= divider; col++ {
			if !reflect.DeepEqual(b.CellAt(col, 0), a.CellAt(col, 0)) {
				t.Errorf("sidebar cell changed during transcript drag: row %d col %d", row, col)
			}
		}
	}
	chatEqual(t, "selection doesn't move divider", navDividerColumn(t, h), divider)
}
