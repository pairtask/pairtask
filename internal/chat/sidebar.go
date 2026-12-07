package chat

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// The sidebar (the operator, 2026-12-07: "sidebar"): the conversations in
// a column on the left, grouped (All, then Spaces, Machines, Agents and
// Rooms), each with its unread count, the open one marked. It replaces the
// tab bar when the terminal is wide enough; Ctrl+B turns it off and on,
// and the choice is kept (Options.SidebarChanged). On a narrower terminal
// the tab bar comes back. Number keys and Tab move as before.

const (
	sidebarWidth    = 24  // the column, its rule included
	sidebarMinTotal = 100 // the narrowest terminal it shows in
)

// sidebarShown: wanted, and the terminal is wide enough for it.
func (m *Model) sidebarShown() bool {
	return m.sidebar && m.termWidth >= sidebarMinTotal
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

// contentWidth is the width left for the conversation beside the sidebar.
func (m *Model) contentWidth() int {
	if m.sidebarShown() {
		return m.termWidth - sidebarWidth
	}
	return m.termWidth
}

// sidebarGroup is one heading of the sidebar and its conversations.
type sidebarGroup struct {
	title string
	views []ConversationView
}

// sidebarGroups sorts the visible conversations under their headings, in
// bar order within each.
func (m *Model) sidebarGroups() (ConversationView, []sidebarGroup) {
	groups := []sidebarGroup{{title: "SPACES"}, {title: "⇄ MACHINES"}, {title: "AGENTS"}, {title: "ROOMS"}}
	var all ConversationView
	for _, c := range m.conversationViews() {
		switch {
		case c.All:
			all = c
		case c.Hidden:
		default:
			groups[groupOf(c)].views = append(groups[groupOf(c)].views, c)
		}
	}
	return all, groups
}

// groupOf is the heading a conversation goes under.
func groupOf(c ConversationView) int {
	switch {
	case strings.HasPrefix(c.ID, "space:"):
		return 0
	case c.Contact != "":
		return 1
	case strings.HasPrefix(c.ID, "#"):
		return 3
	}
	return 2 // agents and groups of agents
}

// sidebarLines is the column, height rows tall, each sidebarWidth wide with
// its rule. A list taller than the column keeps the open conversation in
// view and says how many more there are.
func (m *Model) sidebarLines(height int) []string {
	rows := m.sidebarRows()
	rows = sidebarWindow(rows, m.selectedRow(rows), height)
	out := make([]string, height)
	for i := range out {
		out[i] = padCells(rowAt(rows, i), sidebarWidth-1) + ruleStyle.Render("│")
	}
	return out
}

// sidebarRows are All, then each heading that has conversations, with its
// conversations under it.
func (m *Model) sidebarRows() []string {
	all, groups := m.sidebarGroups()
	rows := []string{sidebarRow(all)}
	for _, g := range groups {
		rows = append(rows, g.rows()...)
	}
	return rows
}

// rows are the heading and its conversations, or none when it has none.
func (g sidebarGroup) rows() []string {
	if len(g.views) == 0 {
		return nil
	}
	rows := []string{mutedStyle.Render(" " + g.title)}
	for _, c := range g.views {
		rows = append(rows, sidebarRow(c))
	}
	return rows
}

// rowAt is rows[i], or "" past the end.
func rowAt(rows []string, i int) string {
	if i < len(rows) {
		return rows[i]
	}
	return ""
}

// sidebarRow is one conversation: marked when open, its name cut to fit,
// its unread count at the right.
func sidebarRow(c ConversationView) string {
	name := "All"
	if !c.All {
		name = strings.TrimPrefix(cmpLabel(c), "⇄ ")
	}
	badge := ""
	if c.Unread > 0 {
		badge = " •" + strconv.Itoa(c.Unread)
	}
	mark := "  "
	if c.Selected {
		mark = "▸ "
	}
	room := sidebarWidth - 1 - len([]rune(mark)) - ansi.StringWidth(badge) - 1
	text := mark + padCells(ansi.Truncate(name, max(1, room), "…"), room) + badge
	switch {
	case c.Selected:
		return pickStyle.Render(padCells(text, sidebarWidth-1))
	case c.Pending:
		return mutedStyle.Render(text)
	}
	return text
}

func cmpLabel(c ConversationView) string {
	if c.Label != "" {
		return safe(c.Label)
	}
	return safe(c.ID)
}

// selectedRow is the row of the open conversation, or 0.
func (m *Model) selectedRow(rows []string) int {
	for i, r := range rows {
		if strings.HasPrefix(ansi.Strip(r), "▸ ") {
			return i
		}
	}
	return 0
}

// sidebarWindow cuts rows to height, keeping row keep in view and ending
// with "+N more" when some don't fit.
func sidebarWindow(rows []string, keep, height int) []string {
	if len(rows) <= height || height < 2 {
		return rows
	}
	shown := height - 1
	start := max(0, min(keep-shown+1, len(rows)-shown))
	if keep < shown {
		start = 0
	}
	out := append([]string{}, rows[start:start+shown]...)
	return append(out, mutedStyle.Render(" +"+strconv.Itoa(len(rows)-shown)+" more"))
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
