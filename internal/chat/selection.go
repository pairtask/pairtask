package chat

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Selecting the conversation's text (Siamion, 2026-12-09): with the mouse
// captured for the wheel and the divider, the chat draws its own selection.
// A drag selects from where it pressed to where it is, as text runs: to the
// end of the first row, whole rows between, and the last row up to the
// pointer. It never leaves the conversation: a pointer over the nav counts
// as the conversation's left edge, so no nav cell is highlighted or copied.
// The release copies the selected text, each row's trailing spaces cut.
// A terminal's own selection (Shift or Option held) is the terminal's.

type point struct{ x, y int }

type selection struct{ from, to point }

var selectStyle = lipgloss.NewStyle().Reverse(true)

// chatLeft is the conversation's first column.
func (m *Model) chatLeft() int {
	if m.sidebarShown() {
		return m.sidebarCols()
	}
	return 0
}

// clampToChat is the pointer, moved off the nav onto the conversation's
// left edge.
func (m *Model) clampToChat(ms tea.Mouse) point {
	return point{max(ms.X, m.chatLeft()), max(0, ms.Y)}
}

// ordered is the selection from its top-left end.
func (s selection) ordered() (point, point) {
	a, b := s.from, s.to
	if b.y < a.y || (b.y == a.y && b.x < a.x) {
		a, b = b, a
	}
	return a, b
}

// span is the columns [from, to) the selection covers on row y.
func (m *Model) span(y int, a, b point) (int, int) {
	left, right := m.chatLeft(), m.termWidth
	from, to := left, right
	if y == a.y {
		from = max(left, a.x)
	}
	if y == b.y {
		to = min(right, b.x)
	}
	return from, to
}

// withSelection highlights the selected cells of the screen.
func (m *Model) withSelection(screen string) string {
	if !m.selecting() {
		return screen
	}
	a, b := m.sel.ordered()
	rows := strings.Split(screen, "\n")
	for y := max(0, a.y); y <= b.y && y < len(rows); y++ {
		from, to := m.span(y, a, b)
		if to <= from {
			continue
		}
		row := rows[y]
		mid := selectStyle.Render(ansi.Strip(ansi.Cut(row, from, to)))
		rows[y] = ansi.Cut(row, 0, from) + mid + ansi.Cut(row, to, ansi.StringWidth(row))
	}
	return strings.Join(rows, "\n")
}

// selecting: a drag has moved off the cell it pressed.
func (m *Model) selecting() bool {
	return m.sel != nil && m.sel.from != m.sel.to
}

// copySelection ends the selection and copies its text; a click that
// didn't drag copies nothing.
func (m *Model) copySelection() tea.Cmd {
	defer func() { m.sel = nil }()
	if !m.selecting() {
		return nil
	}
	a, b := m.sel.ordered()
	rows := strings.Split(ansi.Strip(m.screen()), "\n")
	var out []string
	for y := max(0, a.y); y <= b.y && y < len(rows); y++ {
		from, to := m.span(y, a, b)
		if to <= from {
			continue
		}
		out = append(out, strings.TrimRight(ansi.Cut(rows[y], from, to), " "))
	}
	text := strings.TrimRight(strings.Join(out, "\n"), "\n")
	if text == "" {
		return nil
	}
	m.status = "copied the selection"
	return tea.SetClipboard(text)
}
