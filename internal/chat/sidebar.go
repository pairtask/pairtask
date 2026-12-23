package chat

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// The sidebar (the operator, 2026-12-07: "sidebar"; drawn to the home
// desktop's canvas frames, 2026-12-08): the nav (nav.go) in a column on
// the left, under its headings, each row with its number, the open one on
// the selection band, the closed conversations summed up and the keys at
// the end. It replaces the top strip when the terminal is wide enough;
// Ctrl+B turns it off and on, and the choice is kept
// (Options.SidebarChanged). On a narrower terminal the strip comes back,
// with the same numbers.

const (
	sidebarWidth    = 32  // the column, its rule included, until it is dragged (§2)
	sidebarMinTotal = 100 // the narrowest terminal it shows in
	sidebarMin      = 24  // the narrowest the divider can be dragged to
	chatMinWidth    = 56  // what the divider always leaves the conversation
)

// sidebarShown: wanted, and the terminal is wide enough for it.
func (m *Model) sidebarShown() bool {
	return m.sidebar && m.termWidth >= sidebarMinTotal
}

// overSidebar: the pointer is on the sidebar's column.
func (m *Model) overSidebar(x int) bool {
	return m.sidebarShown() && x < m.sidebarCols()
}

// toggleSidebar turns the sidebar off or on, and says so to whoever keeps
// the choice.
func (m *Model) toggleSidebar() tea.Cmd {
	m.sidebar = !m.sidebar
	m.resize(tea.WindowSizeMsg{Width: m.termWidth, Height: m.height})
	if m.opts.SidebarChanged != nil {
		m.opts.SidebarChanged(m.sidebar)
	}
	return nil
}

// sidebarCols is the column's width, its rule included: as dragged, kept
// between sidebarMin and what leaves the conversation chatMinWidth.
func (m *Model) sidebarCols() int {
	w := m.navWidth
	if w == 0 {
		w = sidebarWidth
	}
	return max(sidebarMin, min(w, m.termWidth-chatMinWidth))
}

// contentWidth is the width left for the conversation beside the sidebar.
func (m *Model) contentWidth() int {
	if m.sidebarShown() {
		return m.termWidth - m.sidebarCols()
	}
	return m.termWidth
}

func padLeft(s string, width int) string {
	return strings.Repeat(" ", max(0, width-ansi.StringWidth(s))) + s
}

// fitName cuts a name to width cells.
func fitName(name string, width int) string {
	return ansi.Truncate(name, max(1, width), "…")
}

// padCells pads s with spaces to width cells.
func padCells(s string, width int) string {
	return s + strings.Repeat(" ", max(0, width-ansi.StringWidth(s)))
}

// withSidebar puts the column to the left of the screen's rows.
func (m *Model) withSidebar(rows []string) []string {
	side := m.sidebarLines(len(rows))
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = side[i] + r
	}
	return out
}
