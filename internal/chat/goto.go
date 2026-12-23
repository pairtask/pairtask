package chat

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Go to (the chat design of 2026-12-22, §3): Ctrl+G, or a click on "+ N
// more connected", lists every place in sidebar order with its number,
// agents on other machines included. Typing filters by name, machine and
// owner; digits alone go to that number. It takes the sidebar's place, or
// covers the messages when there is no sidebar. It never touches the
// draft.

// goTo is Go to while it is open.
type goTo struct {
	text   string // what is typed
	sel    int    // the highlighted match
	offset int    // the first match shown, so the highlighted one stays in view
}

// goToCovers: Go to is open over the messages, so none of them is shown.
func (m *Model) goToCovers() bool {
	return m.goTo != nil && !m.sidebarShown()
}

// openGoTo opens Go to, empty, the open conversation highlighted.
func (m *Model) openGoTo() {
	m.goTo = &goTo{}
	for i, it := range m.navItems() {
		if it.kind != navAgent && it.view.Selected {
			m.goTo.sel = i
			break
		}
	}
}

// goToKey takes every key while Go to is open.
func (m *Model) goToKey(msg tea.KeyPressMsg) tea.Cmd {
	switch {
	case msg.Code == tea.KeyEscape, msg.Code == 'g' && msg.Mod == tea.ModCtrl:
		m.goTo = nil
	case msg.Code == tea.KeyEnter:
		m.goToOpen()
	case msg.Code == tea.KeyUp, msg.Code == tea.KeyDown:
		m.goToMove(msg.Code == tea.KeyDown)
	default:
		m.goToType(msg)
	}
	return nil
}

// goToMove moves the highlight one match down or up, within the matches.
func (m *Model) goToMove(down bool) {
	g := m.goTo
	if down {
		g.sel = min(max(0, len(m.goToMatches())-1), g.sel+1)
		return
	}
	g.sel = max(0, g.sel-1)
}

// goToType edits what is typed: Backspace takes a character off, a printable
// key adds one; the highlight goes back to the first match.
func (m *Model) goToType(msg tea.KeyPressMsg) {
	g := m.goTo
	switch {
	case msg.Code == tea.KeyBackspace:
		g.text = dropLastRune(g.text)
	case msg.Text != "" && msg.Mod&^tea.ModShift == 0:
		g.text += msg.Text
	default:
		return
	}
	g.sel, g.offset = 0, 0
}

func dropLastRune(s string) string {
	r := []rune(s)
	return string(r[:max(0, len(r)-1)])
}

// goToOpen opens the typed number, or the highlighted match, and closes.
func (m *Model) goToOpen() {
	text := strings.TrimSpace(m.goTo.text)
	if n, err := strconv.Atoi(text); err == nil && n > 0 {
		m.goTo = nil
		m.openNumbered(n)
		return
	}
	matches := m.goToMatches()
	if len(matches) == 0 {
		return // nothing to open; Go to stays, the text with it
	}
	it := matches[min(m.goTo.sel, len(matches)-1)]
	m.goTo = nil
	m.openNavItem(it)
}

// goToMatches are the places that match the typed text, those whose name
// starts with it first, each group in sidebar order.
func (m *Model) goToMatches() []navItem {
	items := m.navItems()
	text := strings.ToLower(strings.TrimSpace(m.goTo.text))
	if text == "" {
		return items
	}
	if _, err := strconv.Atoi(text); err == nil {
		return numbered(items, text)
	}
	var first, rest []navItem
	for _, it := range items {
		name := strings.ToLower(ansi.Strip(it.name))
		switch {
		case strings.HasPrefix(name, text):
			first = append(first, it)
		case strings.Contains(name, text), strings.Contains(strings.ToLower(m.goToWhere(it)), text):
			rest = append(rest, it)
		}
	}
	return append(first, rest...)
}

// numbered are the items whose number starts with the typed digits.
func numbered(items []navItem, digits string) []navItem {
	var out []navItem
	for _, it := range items {
		if strings.HasPrefix(strconv.Itoa(it.num), digits) {
			out = append(out, it)
		}
	}
	return out
}

// goToWhere is what Go to shows muted at a row's right: an agent's machine,
// a machine's owner, a hosted room's machine.
func (m *Model) goToWhere(it navItem) string {
	if it.kind == navAgent {
		return strings.Join(nonEmpty(m.agentMachine(it), it.right), " · ") // its machine, then why it can't be reached
	}
	parts := []string{it.right} // a machine's state first: sync cut, unpaired, not seen
	switch {
	case it.owner != "":
		parts = append(parts, it.owner)
	case it.aside != "" && it.aside != noNameSet:
		parts = append(parts, strings.TrimSpace(strings.TrimPrefix(it.aside, "@")))
	}
	if it.group == navPeers {
		for _, n := range it.notes {
			parts = append(parts, n.text) // "1 agent not shared": what the column folds away; a room's members are its top line's
		}
	}
	return strings.Join(nonEmpty(parts...), " · ")
}

// agentMachine is the machine an agent on another machine is on: its
// pairing's name, or the space roster's scope.
func (m *Model) agentMachine(it navItem) string {
	if it.key.isContact() {
		return safe(m.contactLabelOf(it.key))
	}
	_, machine, _ := strings.Cut(strings.TrimSpace(it.prefix), "@"+it.agent+"@")
	return safe(machine)
}

// goToLines are Go to's rows at width, height rows tall: the line being
// typed, the matches from the one that keeps the highlighted one in view,
// "+ N more: type to find" when some don't fit, and the foot.
func (m *Model) goToLines(width, height int) []sidebarLine {
	head := sidebarLine{text: " " + mutedStyle.Render("Go to ") + m.goTo.text + "█"}
	lines := []sidebarLine{head, {}}
	foot := m.goToFoot(width)
	matches := m.goToMatches()
	if len(matches) == 0 {
		lines = append(lines, sidebarLine{text: " " + mutedStyle.Render(fitName(`Nothing called "`+m.goTo.text+`"`, width-2))})
		return pinFoot(lines, foot, height)
	}
	lines = append(lines, m.goToMatchLines(matches, width, max(1, height-len(lines)-len(foot)))...)
	return pinFoot(lines, foot, height)
}

// pinFoot puts the foot on the last rows, so it doesn't move while you type.
func pinFoot(lines, foot []sidebarLine, height int) []sidebarLine {
	for len(lines)+len(foot) < height {
		lines = append(lines, sidebarLine{})
	}
	return append(lines, foot...)
}

// goToMatchLines are the matches' rows that fit in room rows, the
// highlighted one in view, and "+ N more: type to find" for the rest.
func (m *Model) goToMatchLines(matches []navItem, width, room int) []sidebarLine {
	m.goTo.sel = min(m.goTo.sel, len(matches)-1)
	blocks := make([][]sidebarLine, len(matches))
	for i, it := range matches {
		blocks[i] = m.goToBlock(it, width, i == m.goTo.sel)
	}
	start, end := m.goToWindow(blocks, room)
	var lines []sidebarLine
	for _, b := range blocks[start:end] {
		lines = append(lines, b...)
	}
	if hidden := len(matches) - (end - start); hidden > 0 {
		lines = append(lines, sidebarLine{text: "      " + mutedStyle.Render("+ "+strconv.Itoa(hidden)+" more: type to find")}) // in the names' column
	}
	return lines
}

// goToFoot is the keys, and the closed conversations' summary when any.
func (m *Model) goToFoot(width int) []sidebarLine {
	foot := []sidebarLine{{}, {text: " " + mutedStyle.Render(fitName("Enter open · Esc close", width-2))}}
	if hidden, unread := m.hiddenCounts(); hidden > 0 {
		foot = append([]sidebarLine{{text: " " + mutedStyle.Render(strconv.Itoa(hidden)+" hidden · "+strconv.Itoa(unread)+" unread")}}, foot...)
	}
	return foot
}

// goToWindow is which matches show in room rows, [start, end): from the
// remembered first one, moved so the highlighted one is in view, one row
// kept for "+ N more" when they don't all fit.
func (m *Model) goToWindow(blocks [][]sidebarLine, room int) (int, int) {
	if rowsOf(blocks) <= room {
		return 0, len(blocks)
	}
	room = max(1, room-1)
	g := m.goTo
	g.offset = min(g.offset, g.sel)
	for g.offset < g.sel && rowsOf(blocks[g.offset:g.sel+1]) > room {
		g.offset++
	}
	return g.offset, max(fitBlocks(blocks, g.offset, room), g.offset+1)
}

// fitBlocks is where the blocks from start that fit in room rows end.
func fitBlocks(blocks [][]sidebarLine, start, room int) int {
	end, used := start, 0
	for end < len(blocks) && used+len(blocks[end]) <= room {
		used += len(blocks[end])
		end++
	}
	return end
}

func rowsOf(blocks [][]sidebarLine) int {
	n := 0
	for _, b := range blocks {
		n += len(b)
	}
	return n
}

// goToBlock is a match's row, and at most one more under it for what
// doesn't fit at the right, cut with "…".
func (m *Model) goToBlock(it navItem, width int, sel bool) []sidebarLine {
	row, more := m.goToRow(it, width, sel)
	line := sidebarLine{text: row, action: sideAction{sideGoTo, it.key}, item: it}
	block := []sidebarLine{line}
	if more != "" {
		line.text = "      " + mutedStyle.Render(fitName(more, width-7))
		block = append(block, line)
	}
	return block
}

// goToRow is a match: its number in a two-cell muted column, its glyph,
// its name, and at the right its count (!N or unread) or, without one,
// where it is. What doesn't fit there is returned for the row under it; the
// name is never what is cut short for it.
func (m *Model) goToRow(it navItem, width int, sel bool) (string, string) {
	num := padLeft(strconv.Itoa(it.num), 2)
	name := rowName(it)
	room := width - 7 // the number, the glyph, their cells and the last cell
	right, more := m.goToRight(it, ansi.StringWidth(name), room)
	name = ansi.Truncate(name, max(1, room-ansi.StringWidth(right.text)-min(2, len(right.text))), "…")
	gap := strings.Repeat(" ", max(1, width-6-ansi.StringWidth(name)-ansi.StringWidth(right.text)-1))
	return renderParts([]styledPart{{" " + num, &mutedStyle}, {" ", nil}, m.sideGlyph(it), {" ", nil}, {name, m.rowNameStyle(it)}, {gap, nil}, right, {" ", nil}}, sel), more
}

// goToRight is what a match shows at its right, and what goes on the row
// under it: a count first, where it is under it; else where it is, under
// the name when it doesn't fit beside it.
func (m *Model) goToRight(it navItem, name, room int) (styledPart, string) {
	where := m.goToWhere(it)
	if count := m.goToCount(it); count.text != "" {
		return count, where
	}
	if name+2+ansi.StringWidth(where) > room {
		return styledPart{}, where
	}
	return styledPart{where, &mutedStyle}, ""
}

// goToCount is a match's waiting or unread count, as the sidebar shows it.
func (m *Model) goToCount(it navItem) styledPart {
	switch {
	case it.needs > 0:
		return styledPart{"!" + thousands(it.needs), &needStyle}
	case it.unread > 0:
		return styledPart{thousands(it.unread), nil}
	}
	return styledPart{}
}

// goToRows are Go to over the messages, height rows tall, a cell in.
func (m *Model) goToRows(height int) []renderLine {
	lines := m.goToLines(m.innerWidth(), height)
	rows := make([]renderLine, height)
	for i := range min(height, len(lines)) {
		rows[i] = renderLine{text: " " + lines[i].text}
	}
	m.goToAt = lines
	return rows
}

// goToClick opens the Go to row clicked over the messages.
func (m *Model) goToClick(y int) tea.Cmd {
	top, _ := m.transcriptRows()
	line, ok := lineAt(m.goToAt, y-top)
	if !ok || line.action.kind != sideGoTo {
		return nil
	}
	m.goTo = nil
	m.openNavItem(line.item)
	return nil
}

// lineAt is lines[i], and whether there is one.
func lineAt(lines []sidebarLine, i int) (sidebarLine, bool) {
	if i < 0 || i >= len(lines) {
		return sidebarLine{}, false
	}
	return lines[i], true
}
