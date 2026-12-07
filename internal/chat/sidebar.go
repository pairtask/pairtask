package chat

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// The sidebar (the operator, 2026-12-07: "sidebar"): the conversations in
// a column on the left, grouped (All, then Spaces, Machines, Agents and
// Rooms), each with the number its key reaches and its unread count, the
// open one marked, and the closed ones summed up at the end. It replaces
// the tab bar when the terminal is wide enough; Ctrl+B turns it off and
// on, and the choice is kept (Options.SidebarChanged). On a narrower
// terminal the tab bar comes back. Number keys and Tab move as before.

const (
	sidebarWidth    = 24  // the column, its rule included
	sidebarMinTotal = 100 // the narrowest terminal it shows in
)

// sidebarShown: wanted, and the terminal is wide enough for it.
func (m *Model) sidebarShown() bool {
	return m.sidebar && m.termWidth >= sidebarMinTotal
}

// overSidebar: the pointer is on the sidebar's column.
func (m *Model) overSidebar(x int) bool {
	return m.sidebarShown() && x < sidebarWidth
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

// The headings, in order.
const (
	groupSpaces = iota
	groupMachines
	groupAgents
	groupRooms
)

// sidebarGroup is one heading of the sidebar and its conversations.
type sidebarGroup struct {
	title string
	views []ConversationView
}

// sidebarGroups sorts the visible conversations under their headings by
// what each one is, in bar order within each.
func (m *Model) sidebarGroups() (ConversationView, []sidebarGroup) {
	groups := []sidebarGroup{{title: "SPACES"}, {title: "⇄ MACHINES"}, {title: "AGENTS"}, {title: "ROOMS"}}
	var all ConversationView
	for _, e := range m.conversationEntries() {
		switch {
		case e.view.All:
			all = e.view
		case e.view.Hidden:
		default:
			g := &groups[groupOf(e.key)]
			g.views = append(g.views, e.view)
		}
	}
	return all, groups
}

// groupOf is the heading a conversation goes under.
func groupOf(k viewKey) int {
	switch {
	case k.isSpace():
		return groupSpaces
	case k.isContact():
		return groupMachines
	case k.isRoom():
		return groupRooms
	}
	return groupAgents // agents and groups of agents
}

// sidebarLines is the column, height rows tall, each sidebarWidth wide with
// its rule. A list taller than the column keeps the open conversation in
// view and says how many more there are; the closed ones' summary always
// ends it.
func (m *Model) sidebarLines(height int) []string {
	list, selected := m.sidebarList()
	tail := m.sidebarTail()
	rows := append(sidebarWindow(list, selected, max(0, height-len(tail))), tail...)
	out := make([]string, height)
	for i := range out {
		out[i] = padCells(rowAt(rows, i), sidebarWidth-1) + ruleStyle.Render("│")
	}
	return out
}

// sidebarLine is a row of the list: a conversation, or a heading.
type sidebarLine struct {
	text string
	conv bool
}

// sidebarList is All, then each heading that has conversations with its
// conversations under it; and the row of the open conversation.
func (m *Model) sidebarList() ([]sidebarLine, int) {
	all, groups := m.sidebarGroups()
	list := []sidebarLine{{text: sidebarRow(all, -1), conv: true}}
	selected := 0
	for kind, g := range groups {
		if i := g.selectedIndex(); i >= 0 {
			selected = len(list) + 1 + i
		}
		list = append(list, g.lines(kind)...)
	}
	return list, selected
}

// sidebarTail is the closed conversations' summary, when there are any.
func (m *Model) sidebarTail() []string {
	hidden, unread := m.hiddenCounts()
	if hidden == 0 {
		return nil
	}
	return []string{"", mutedStyle.Render(" " + strconv.Itoa(hidden) + " hidden · " + strconv.Itoa(unread) + " unread")}
}

// selectedIndex is the open conversation's place in the group, or -1.
func (g sidebarGroup) selectedIndex() int {
	for i, c := range g.views {
		if c.Selected {
			return i
		}
	}
	return -1
}

// lines are the heading and its conversations, or none when it has none.
func (g sidebarGroup) lines(kind int) []sidebarLine {
	if len(g.views) == 0 {
		return nil
	}
	lines := []sidebarLine{{text: mutedStyle.Render(" " + g.title)}}
	for _, c := range g.views {
		lines = append(lines, sidebarLine{text: sidebarRow(c, kind), conv: true})
	}
	return lines
}

// rowAt is rows[i], or "" past the end.
func rowAt(rows []string, i int) string {
	if i < len(rows) {
		return rows[i]
	}
	return ""
}

// sidebarRow is one conversation of a kind (a heading's index, -1 for All):
// marked when open, the number its key reaches, its name cut to fit, its
// unread count at the right.
func sidebarRow(c ConversationView, kind int) string {
	badge := ""
	if c.Unread > 0 {
		badge = " •" + strconv.Itoa(c.Unread)
	}
	mark := " "
	if c.Selected {
		mark = "▸"
	}
	head := mark + strconv.Itoa(c.Position) + " "
	room := sidebarWidth - 1 - ansi.StringWidth(head) - ansi.StringWidth(badge) - 1
	text := head + padCells(fitName(sidebarName(c, kind), max(1, room)), room) + badge
	switch {
	case c.Selected:
		return pickStyle.Render(padCells(text, sidebarWidth-1))
	case c.Pending:
		return mutedStyle.Render(text)
	}
	return text
}

// headingSays is what a heading already says, which its conversations'
// names drop.
var headingSays = map[int]string{groupSpaces: "Team space · ", groupMachines: "⇄ "}

// sidebarName is the conversation's name without what its heading says.
func sidebarName(c ConversationView, kind int) string {
	if c.All {
		return "All"
	}
	name := safe(c.ID)
	if c.Label != "" {
		name = safe(c.Label)
	}
	return strings.TrimPrefix(name, headingSays[kind])
}

// fitName cuts a name to width cells. A name ending in " · xxxx" (a
// machine's short key, a state) keeps that ending and cuts before it.
func fitName(name string, width int) string {
	if ansi.StringWidth(name) <= width {
		return name
	}
	cut := strings.LastIndex(name, " · ")
	if cut > 0 {
		tail := name[cut:]
		if room := width - ansi.StringWidth(tail); room >= 4 {
			return ansi.Truncate(name[:cut], room, "…") + tail
		}
	}
	return ansi.Truncate(name, width, "…")
}

// sidebarWindow cuts the list to height rows, keeping row keep in view and
// ending with "+N more", N the conversations that don't fit.
func sidebarWindow(list []sidebarLine, keep, height int) []string {
	if len(list) <= height || height < 2 {
		return texts(list)
	}
	shown := height - 1
	start := 0
	if keep >= shown {
		start = min(keep-shown+1, len(list)-shown)
	}
	more := convCount(list) - convCount(list[start:start+shown])
	return append(texts(list[start:start+shown]), mutedStyle.Render(" +"+strconv.Itoa(more)+" more"))
}

func texts(list []sidebarLine) []string {
	out := make([]string, len(list))
	for i, l := range list {
		out[i] = l.text
	}
	return out
}

func convCount(list []sidebarLine) int {
	n := 0
	for _, l := range list {
		if l.conv {
			n++
		}
	}
	return n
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
