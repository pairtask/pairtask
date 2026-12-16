package chat

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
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
	sidebarWidth    = 44  // the column, its rule included, until it is dragged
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

// sidebarLines is the column, height rows tall, each sidebarWidth wide with
// its rule: the nav (nav.go) under its headings, the closed conversations'
// summary and the keys under it. A nav taller than the column keeps the
// open conversation in view and says how many rows more there are.
func (m *Model) sidebarLines(height int) []string {
	list, selected := m.sidebarList()
	tail := m.sidebarTail()
	rows := sidebarWindow(list, selected, max(0, height-len(tail)))
	for len(rows) < height-len(tail) {
		rows = append(rows, "") // the keys stay at the foot of the column
	}
	rows = append(rows, tail...)
	out := make([]string, height)
	for i := range out {
		out[i] = padCells(ansi.Truncate(rowAt(rows, i), m.sidebarCols()-1, ""), m.sidebarCols()-1) + navRule.Render("│")
	}
	return out
}

// sidebarLine is a row of the column: an item, or a heading or a gap.
type sidebarLine struct {
	text string
	conv bool
}

// navHeadings are what each group says above its rows.
func (m *Model) navHeading(group int) string {
	switch group {
	case navRooms:
		return "ROOMS"
	case navHere:
		return "THIS MACHINE · " + m.selfName() + " · you"
	case navPeers:
		return "DIRECT PEERS"
	case navSpaces:
		return "SPACES"
	}
	return ""
}

// sidebarList is the nav's rows with a gap and a heading before each
// group, and the row of the open conversation.
func (m *Model) sidebarList() ([]sidebarLine, int) {
	var list []sidebarLine
	selected, group := 0, navAll
	for _, it := range m.navItems() {
		if it.group != group {
			group = it.group
			list = append(list, sidebarLine{}, sidebarLine{text: mutedStyle.Render(" " + fitName(m.navHeading(group), m.sidebarCols()-2))})
		}
		if it.kind != navAgent && it.view.Selected {
			selected = len(list)
		}
		list = append(list, sidebarLine{text: m.navRow(it), conv: true})
		for _, n := range it.notes {
			list = append(list, sidebarLine{text: mutedStyle.Render(fitName("    "+strings.Repeat(" ", n.depth)+n.text, m.sidebarCols()-2))})
		}
	}
	return list, selected
}

// sidebarTail is the closed conversations' summary, when there are any,
// and the keys.
func (m *Model) sidebarTail() []string {
	tail := []string{""}
	if hidden, unread := m.hiddenCounts(); hidden > 0 {
		tail = append(tail, mutedStyle.Render(" "+strconv.Itoa(hidden)+" hidden · "+strconv.Itoa(unread)+" unread"))
	}
	return append(tail, m.keysLines()...)
}

// keysLines say how to move and jump, /jump for a terminal whose Option
// key never sends Alt, on as many rows as the column's width needs.
func (m *Model) keysLines() []string {
	n := strconv.Itoa(len(m.navItems()))
	parts := []string{"Tab ⇧Tab move", "⏎ open", "Alt+1-" + n + " or /jump N"}
	width := m.sidebarCols() - 2
	var lines []string
	line := ""
	for _, p := range parts {
		if line != "" && ansi.StringWidth(line+" · "+p) > width {
			lines, line = append(lines, mutedStyle.Render(" "+line)), ""
		}
		if line != "" {
			line += " · "
		}
		line += p
	}
	return append(lines, mutedStyle.Render(" "+line))
}

// rowAt is rows[i], or "" past the end.
func rowAt(rows []string, i int) string {
	if i < len(rows) {
		return rows[i]
	}
	return ""
}

// navRow is one row: its number dim, then its glyph, its name and its
// owner dim, cut to fit, and its state or counts at the right. The open
// conversation is on the selection band, its name bold; an agent whose
// address is typed in its machine's draft is dimly marked.
func (m *Model) navRow(it navItem) string {
	num := mutedStyle.Render(padLeft(strconv.Itoa(it.num), 2))
	right := it.counts()
	if it.right != "" {
		right = m.rightLabel(it)
	}
	room := m.sidebarCols() - 1 - 3 - it.depth - ansi.StringWidth(right) - 1
	body := padCells(m.navBody(it, max(1, room-2)), room)
	line := num + " " + strings.Repeat(" ", it.depth) + body + right
	switch {
	case it.kind != navAgent && it.view.Selected:
		return navPick.Bold(true).Render(padCells(ansi.Strip(line), m.sidebarCols()-1))
	case m.agentHinted(it):
		return navHint.Render(padCells(ansi.Strip(line), m.sidebarCols()-1))
	case it.view.Pending:
		return mutedStyle.Render(ansi.Strip(line))
	}
	return line
}

// asideStyle is dim, or yellow while the aside's machine is sync cut.
func asideStyle(it navItem) lipgloss.Style {
	if it.asideCut {
		return navAway
	}
	return mutedStyle
}

// navBody is the glyph, the name and the owner, within width cells.
func (m *Model) navBody(it navItem, width int) string {
	owner := ""
	if it.owner != "" {
		owner = " · " + it.owner
	}
	name, aside := it.name, ""
	if it.aside != "" {
		aside = " " + it.aside
	}
	if ansi.StringWidth(it.glyph+" "+name+aside+owner) > width {
		owner = ""
	}
	if ansi.StringWidth(it.glyph+" "+name+aside) > width {
		aside = ""
		name = ansi.Truncate(name, max(1, width-2), "…")
	}
	glyph := toneStyle(it.tone).Render(it.glyph)
	return glyph + " " + m.navNameStyle(it).Render(name) + asideStyle(it).Render(aside) + mutedStyle.Render(owner)
}

// navNameStyle colours an agent's name by its kind; others are plain.
func (m *Model) navNameStyle(it navItem) lipgloss.Style {
	if it.blocked != "" {
		return mutedStyle
	}
	if it.kind == navAgent || it.group == navHere {
		return agentNameStyle(it.name)
	}
	return lipgloss.NewStyle()
}

// rightLabel is a state at the right: amber while away, dim otherwise.
func (m *Model) rightLabel(it navItem) string {
	if it.tone == toneAway {
		return navAway.Bold(true).Render(it.right)
	}
	return mutedStyle.Render(it.right)
}

func padLeft(s string, width int) string {
	return strings.Repeat(" ", max(0, width-ansi.StringWidth(s))) + s
}

// fitName cuts a name to width cells.
func fitName(name string, width int) string {
	return ansi.Truncate(name, max(1, width), "…")
}

// sidebarWindow cuts the list to height rows, keeping row keep in view and
// ending with "+N more", N the rows that don't fit.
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
