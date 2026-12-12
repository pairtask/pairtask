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
// The release copies the selected text, rejoining lines split for display.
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

// clampToChat is the pointer kept to the transcript: off the nav onto its
// left edge, above its first row onto that row's start, and below its last
// row onto that row's end, so the bar, the composer and the draft are never
// selected.
func (m *Model) clampToChat(ms tea.Mouse) point {
	top, bottom := m.transcriptRows()
	switch {
	case ms.Y < top:
		return point{m.chatLeft(), top}
	case ms.Y > bottom:
		return point{m.termWidth, bottom}
	}
	return point{max(ms.X, m.chatLeft()), ms.Y}
}

// transcriptRows are the screen rows of the conversation's messages.
func (m *Model) transcriptRows() (int, int) {
	l := m.layout()
	top := l.bar
	for _, on := range []bool{l.header, l.agentStatus, l.divider} {
		if on {
			top++
		}
	}
	return top, top + l.transcript - 1
}

// inTranscript: a press on the conversation's messages.
func (m *Model) inTranscript(ms tea.Mouse) bool {
	top, bottom := m.transcriptRows()
	return ms.X >= m.chatLeft() && ms.Y >= top && ms.Y <= bottom
}

// ordered is the selection from its top-left end.
func (s selection) ordered() (point, point) {
	if s.to.before(s.from) {
		return s.to, s.from
	}
	return s.from, s.to
}

// before: p comes earlier in reading order than q.
func (p point) before(q point) bool {
	if p.y != q.y {
		return p.y < q.y
	}
	return p.x < q.x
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
	text := m.selectedText(a, b)
	if text == "" {
		return nil
	}
	m.status = "copied the selection"
	return tea.SetClipboard(text)
}

func (m *Model) selectedText(a, b point) string {
	rows := m.mainArea(m.layout())
	top, _ := m.transcriptRows()
	left := m.chatLeft()
	start, end := max(0, a.y-top), min(len(rows)-1, b.y-top)
	var out strings.Builder
	for i := start; i <= end; i++ {
		from, to := m.span(top+i, a, b)
		row := rows[i]
		from, to = max(from-left, row.clipboard.indent), to-left
		if to <= from {
			continue
		}
		if i > start {
			out.WriteString(row.copyBreak(rows[i-1]))
		}
		visible := ansi.Strip(ansi.Truncate(row.text, m.width, "…"))
		part := ansi.Cut(visible, from, to)
		if i == end || !rows[i+1].clipboard.wrapped {
			part = strings.TrimRight(part, " ")
		}
		out.WriteString(part)
	}
	return strings.TrimRight(out.String(), "\n")
}

func (l renderLine) copyBreak(previous renderLine) string {
	if l.clipboard.wrapped {
		return l.clipboard.gap
	}
	return strings.Repeat("\n", 1+previous.clipboard.hiddenRows)
}
