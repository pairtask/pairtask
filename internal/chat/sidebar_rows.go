package chat

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// The sidebar's rows (the chat design of 2026-12-22, §2): All, Rooms,
// Agents, Machines and Spaces, each under a muted heading, a section with
// nothing in it left out. A row is a glyph, the name in ink and one thing
// at the right. Numbers, members, a machine's agents and a space's
// machines are Go to's (§3), not the column's. Machines that aren't
// connected fold into one "N not connected" row.

// sideAction is what a click on a sidebar row does.
type sideAction struct {
	kind int // sideNone, sideOpen, sideRollup, sideMore
	key  viewKey
}

const (
	sideNone = iota
	sideOpen
	sideRollup
	sideMore
	sideGoTo // a Go to row: opens its item, an agent's address typed
)

// sidebarLine is a row of the column and what a click on it does.
type sidebarLine struct {
	text   string
	action sideAction
	keep   bool    // never the row a short column leaves out
	item   navItem // a Go to row's item
}

// sidebarLines is the column, height rows tall, each sidebarCols wide with
// its rule: the rows under their headings, then the foot.
func (m *Model) sidebarLines(height int) []string {
	tail := m.sidebarTail()
	list := m.fitSidebar(m.sidebarList(), max(0, height-len(tail)))
	if m.goTo != nil { // Go to takes the sidebar's place (§3)
		list, tail = m.goToLines(m.sidebarCols()-1, height), nil
	}
	m.sideRows = make([]sideAction, height)
	m.sideItems = make([]navItem, height)
	out := make([]string, height)
	for i := range out {
		text := ""
		switch {
		case i < len(list):
			text, m.sideRows[i], m.sideItems[i] = list[i].text, list[i].action, list[i].item
		case i >= height-len(tail):
			text = tail[i-(height-len(tail))]
		}
		out[i] = padCells(ansi.Truncate(text, m.sidebarCols()-1, ""), m.sidebarCols()-1) + navRule.Render("│")
	}
	return out
}

// sidebarHeading is a section's heading, in sentence case (§2).
func sidebarHeading(group int) string {
	switch group {
	case navRooms:
		return "Rooms"
	case navHere:
		return "Agents"
	case navPeers:
		return "Machines"
	case navSpaces:
		return "Spaces"
	}
	return ""
}

// sidebarList is every row in order: a blank row and the heading before
// each section, its rows, and under Machines the not-connected rollup.
func (m *Model) sidebarList() []sidebarLine {
	var list, folded []sidebarLine
	group := navAll
	for _, it := range m.navItems() {
		if it.kind == navAgent {
			continue // a machine's agents are in Go to (§3)
		}
		if it.group != group {
			list, folded = append(list, m.rollupLines(folded)...), nil
			group = it.group
			list = append(list, sidebarLine{}, sidebarLine{text: " " + mutedStyle.Render(sidebarHeading(group))})
		}
		line := sidebarLine{text: m.sideRow(it), action: sideAction{sideOpen, it.key}, keep: m.mustShow(it), item: it}
		if it.group == navPeers && !m.connectedRow(it) {
			folded = append(folded, line)
			continue
		}
		list = append(list, line)
	}
	return append(list, m.rollupLines(folded)...)
}

// connectedRow: a machine shown as its own row: connected, sync cut, or
// with something unread, waiting for an ack or open.
func (m *Model) connectedRow(it navItem) bool {
	return it.tone == toneUp || it.tone == toneAway || m.mustShow(it)
}

// mustShow: a row a short column never leaves out: the open one and one
// with something waiting.
func (m *Model) mustShow(it navItem) bool {
	return it.view.Selected || it.view.Pending || it.needs > 0 || it.unread > 0 // a pairing to decide on too
}

// rollupLines are "N not connected", muted, and when it is open, the
// machines it holds under it, muted, with their state at the right.
func (m *Model) rollupLines(folded []sidebarLine) []sidebarLine {
	if len(folded) == 0 {
		return nil
	}
	head := sidebarLine{text: "   " + mutedStyle.Render(strconv.Itoa(len(folded))+" not connected"), action: sideAction{kind: sideRollup}} // in the names' column
	if !m.navRollup {
		return []sidebarLine{head}
	}
	out := []sidebarLine{head}
	for _, l := range folded {
		if l.item.right != "" {
			l.item.owner = "" // its state, not its owner, at the right: unpaired, not seen, 2h (§2)
		}
		l.text = mutedStyle.Render(ansi.Strip(m.sideRow(l.item)))
		out = append(out, l)
	}
	return out
}

// fitSidebar cuts the rows to height. Machines give way first, to "+ N
// more connected", which opens Go to; the open row and rows with
// something waiting stay. Past that, the scrolling window.
func (m *Model) fitSidebar(list []sidebarLine, height int) []sidebarLine {
	if len(list) <= height {
		return list
	}
	return m.windowSidebar(foldMachines(list, len(list)-height+1), height)
}

// foldMachines leaves out up to over machine rows, from the bottom, for
// one "+ N more connected" row; rows that must show stay.
func foldMachines(list []sidebarLine, over int) []sidebarLine {
	start, end := machineRows(list)
	var kept []sidebarLine
	dropped := 0
	for i := end - 1; i >= start; i-- {
		if dropped < over && canFold(list[i]) {
			dropped++
			continue
		}
		kept = append([]sidebarLine{list[i]}, kept...)
	}
	if dropped == 0 {
		return list
	}
	more := sidebarLine{text: "   " + mutedStyle.Render("+ "+strconv.Itoa(dropped)+" more connected"), action: sideAction{kind: sideMore}}
	out := append(append(slices.Clone(list[:start]), kept...), more)
	return append(out, list[end:]...)
}

// canFold: a machine row a short column may leave out.
func canFold(l sidebarLine) bool {
	return !l.keep && l.action.kind == sideOpen
}

// windowSidebar is today's scrolling window, for when even without the
// machines the rows don't fit: the open row in view, "+N more" the rows
// left out, which opens Go to.
func (m *Model) windowSidebar(list []sidebarLine, height int) []sidebarLine {
	if len(list) <= height || height < 2 {
		return list[:min(len(list), max(0, height))]
	}
	shown := height - 1
	start := windowStart(m.openLine(list), shown, len(list))
	more := sidebarLine{text: " " + mutedStyle.Render("+"+strconv.Itoa(opensOutside(list, start, start+shown))+" more"), action: sideAction{kind: sideMore}}
	return append(slices.Clone(list[start:start+shown]), more)
}

// openLine is the open conversation's own row in list, or 0: the row drawn
// as open, not another that opens the same conversation (a roster machine
// opens its space).
func (m *Model) openLine(list []sidebarLine) int {
	for i, l := range list {
		if l.action.kind == sideOpen && l.item.view.Selected {
			return i
		}
	}
	return 0
}

// windowStart is the first row of a window of shown rows that keeps row
// keep in view.
func windowStart(keep, shown, total int) int {
	if keep < shown {
		return 0
	}
	return min(keep-shown+1, total-shown)
}

// opensOutside counts the rows that open a conversation outside
// [start, end).
func opensOutside(list []sidebarLine, start, end int) int {
	n := 0
	for i, l := range list {
		if l.action.kind == sideOpen && (i < start || i >= end) {
			n++
		}
	}
	return n
}

// machineRows is the Machines section's rows, [start, end): from under its
// heading to the first row that doesn't open a machine.
func machineRows(list []sidebarLine) (int, int) {
	start := slices.IndexFunc(list, func(l sidebarLine) bool {
		return l.action.kind == sideNone && strings.Contains(ansi.Strip(l.text), sidebarHeading(navPeers))
	})
	if start < 0 {
		return 0, 0
	}
	start++
	end := start
	for end < len(list) && list[end].action.kind == sideOpen {
		end++
	}
	return start, end
}

// sidebarTail is the closed conversations' summary, when there are any,
// and the foot (§2).
func (m *Model) sidebarTail() []string {
	tail := []string{""}
	if hidden, unread := m.hiddenCounts(); hidden > 0 {
		tail = append(tail, " "+mutedStyle.Render(strconv.Itoa(hidden)+" hidden · "+strconv.Itoa(unread)+" unread"))
	}
	return append(tail, " "+mutedStyle.Render(fitName("Ctrl+G go to · Tab next", m.sidebarCols()-3)))
}

// sideRow is one row: a cell, the glyph and a cell, the name in ink cut
// with "…", two cells, then the one thing at the right and a cell. The open
// row is the sel band across the width, its glyph keeping its colour.
func (m *Model) sideRow(it navItem) string {
	width := m.sidebarCols() - 1
	open := it.kind != navAgent && it.view.Selected
	right := m.sideRight(it)
	room := width - 3 - ansi.StringWidth(right.text) - 1
	if right.text != "" {
		room -= 2
	}
	name := ansi.Truncate(rowName(it), max(1, room), "…")
	gap := strings.Repeat(" ", max(1, width-3-ansi.StringWidth(name)-ansi.StringWidth(right.text)-1))
	return renderParts([]styledPart{{" ", nil}, m.sideGlyph(it), {" ", nil}, {name, m.rowNameStyle(it)}, {gap, nil}, right, {" ", nil}}, open)
}

// rowNameStyle is an agent's own colour for its name; nil, ink, for
// every other row.
func (m *Model) rowNameStyle(it navItem) *lipgloss.Style {
	slot := m.idSlot(navAgentID(it))
	if slot == 0 {
		return nil
	}
	style := slotStyle(slot - 1)
	return &style
}

// styledPart is text and its style; nil for ink.
type styledPart struct {
	text  string
	style *lipgloss.Style
}

// renderParts renders the parts, on the sel band when open: each part
// keeps its own colour, so the green dot stays green.
func renderParts(parts []styledPart, open bool) string {
	var b strings.Builder
	for _, p := range parts {
		style := lipgloss.NewStyle()
		if p.style != nil {
			style = *p.style
		}
		if open {
			style = style.Background(lipgloss.Color(theme.sel))
		}
		b.WriteString(style.Render(p.text))
	}
	return b.String()
}

// sideGlyph is a row's glyph: "#" muted for a room, "●" green for a
// connected agent or machine, the state's glyph for one that isn't, blank
// for All and spaces.
func (m *Model) sideGlyph(it navItem) styledPart {
	switch {
	case it.group == navRooms:
		return styledPart{"#", &mutedStyle}
	case it.group == navHere && m.online(it.key.agent()):
		return styledPart{"●", &navUp}
	case it.group == navPeers:
		style := toneStyle(it.tone)
		return styledPart{toneGlyph(it.tone), &style}
	}
	return styledPart{" ", nil}
}

// online: the agent is connected here now.
func (m *Model) online(agent string) bool {
	for _, a := range m.agents.list {
		if a.AgentID == agent {
			return true
		}
	}
	return false
}

// sideRight is the one thing at a row's right (§2), the first that
// applies: "!N" gold bold, "sync cut" gold, "new" for a room you were
// added to, the unread count in ink, the
// owner muted when it is another person, a room's host machine muted.
func (m *Model) sideRight(it navItem) styledPart {
	switch {
	case it.needs > 0:
		return styledPart{"!" + thousands(it.needs), &needStyle}
	case it.tone == toneAway:
		return styledPart{it.right, &goldStyle}
	case it.added || it.unread > 0:
		return newsPart(it)
	}
	return wherePart(it)
}

// wherePart is whose a row is or where: the owner, the host machine, or
// what else stands at its right.
func wherePart(it navItem) styledPart {
	switch {
	case it.owner != "":
		return styledPart{it.owner, &mutedStyle}
	case it.aside != "" && it.aside != noNameSet:
		return styledPart{strings.TrimSpace(strings.TrimPrefix(it.aside, "@")), &mutedStyle}
	case it.right != "":
		return styledPart{it.right, &mutedStyle}
	}
	return styledPart{}
}

// newsPart is "new" for a room you were added to, else its unread count.
func newsPart(it navItem) styledPart {
	if it.added {
		return styledPart{"new", &mutedStyle}
	}
	return styledPart{thousands(it.unread), nil}
}

// thousands is n with a comma every three digits.
func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// sidebarClick does what the clicked row does: opens its conversation,
// opens or closes "N not connected" in place, or opens Go to for "+ N
// more connected".
func (m *Model) sidebarClick(y int) tea.Cmd {
	if y < 0 || y >= len(m.sideRows) {
		return nil
	}
	switch a := m.sideRows[y]; a.kind {
	case sideOpen:
		m.selectView(a.key)
	case sideRollup:
		m.navRollup = !m.navRollup
	case sideMore:
		m.openGoTo()
	case sideGoTo:
		m.goTo = nil
		m.openNavItem(m.sideItems[y])
	}
	return nil
}

// rowName is a row's name; a machine with none is "no name · bbbb", four
// characters of its key, so two can be told apart (§2).
func rowName(it navItem) string {
	if it.aside == noNameSet {
		return "no name · " + ansi.Strip(it.name)
	}
	return ansi.Strip(it.name)
}
