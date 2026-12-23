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
	text string // what is typed
	sel  int    // the highlighted match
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
	g := m.goTo
	switch {
	case msg.Code == tea.KeyEscape, msg.Code == 'g' && msg.Mod == tea.ModCtrl:
		m.goTo = nil
	case msg.Code == tea.KeyEnter:
		m.goToOpen()
	case msg.Code == tea.KeyUp:
		g.sel = max(0, g.sel-1)
	case msg.Code == tea.KeyDown:
		g.sel = min(max(0, len(m.goToMatches())-1), g.sel+1)
	case msg.Code == tea.KeyBackspace:
		g.text, g.sel = dropLastRune(g.text), 0
	case msg.Text != "" && msg.Mod&^tea.ModShift == 0:
		g.text, g.sel = g.text+msg.Text, 0
	}
	return nil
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
		m.jumpNav(n)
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
	var parts []string
	switch {
	case it.kind == navAgent:
		parts = append(parts, m.agentMachine(it))
	case it.owner != "":
		parts = append(parts, it.owner)
	case it.aside != "" && it.aside != noNameSet:
		parts = append(parts, strings.TrimSpace(strings.TrimPrefix(it.aside, "@")))
	}
	for _, n := range it.notes {
		if it.group == navPeers {
			parts = append(parts, n.text) // "1 agent not shared": what the column folds away; a room's members are its top line's
		}
	}
	if it.right != "" {
		parts = append(parts, it.right) // "last known", why an agent can't be reached, "unpaired"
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
// typed, then the matches, the highlighted one on the sel band.
func (m *Model) goToLines(width, height int) []sidebarLine {
	head := sidebarLine{text: " " + mutedStyle.Render("Go to ") + m.goTo.text + "█"}
	lines := []sidebarLine{head, {}}
	matches := m.goToMatches()
	if len(matches) == 0 {
		return append(lines, sidebarLine{text: " " + mutedStyle.Render(fitName(`Nothing called "`+m.goTo.text+`"`, width-2))})
	}
	room := max(1, height-len(lines))
	if hidden, _ := m.hiddenCounts(); hidden > 0 {
		room = max(1, room-1) // the closed conversations' summary keeps its row
	}
	shown := matches
	if len(matches) > room {
		shown = matches[:max(0, room-1)]
	}
	sel := min(m.goTo.sel, len(matches)-1)
	for i, it := range shown {
		row, more := m.goToRow(it, width, i == sel)
		line := sidebarLine{text: row, action: sideAction{sideGoTo, it.key}, item: it}
		lines = append(lines, line)
		for _, part := range wrapNonEmpty(more, width-7) { // what didn't fit at the right, on rows of its own
			line.text = "      " + mutedStyle.Render(part)
			lines = append(lines, line)
		}
	}
	if len(shown) < len(matches) {
		lines = append(lines, sidebarLine{text: " " + mutedStyle.Render("+ "+strconv.Itoa(len(matches)-len(shown))+" more: type to find")})
	}
	if hidden, unread := m.hiddenCounts(); hidden > 0 && len(lines) < height {
		lines = append(lines, sidebarLine{text: " " + mutedStyle.Render(strconv.Itoa(hidden)+" hidden · "+strconv.Itoa(unread)+" unread")})
	}
	return lines
}

// goToRow is a match: its number in a two-cell muted column, its glyph,
// its name, where it is at the right.
// When where doesn't fit beside the name it is returned to go on a row of
// its own; the name is never the one cut short for it.
func (m *Model) goToRow(it navItem, width int, sel bool) (string, string) {
	num := padLeft(strconv.Itoa(it.num), 2)
	name, where, more := rowName(it), m.goToWhere(it), ""
	room := width - 7 // the number, the glyph, their cells and the last cell
	if ansi.StringWidth(name)+2+ansi.StringWidth(where) > room {
		where, more = "", where
	}
	name = ansi.Truncate(name, max(1, room-ansi.StringWidth(where)-min(2, len(where))), "…")
	gap := strings.Repeat(" ", max(1, width-6-ansi.StringWidth(name)-ansi.StringWidth(where)-1))
	return renderParts([]styledPart{{" " + num, &mutedStyle}, {" ", nil}, m.sideGlyph(it), {" " + name + gap, nil}, {where, &mutedStyle}, {" ", nil}}, sel), more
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
	if i := y - top; i >= 0 && i < len(m.goToAt) && m.goToAt[i].action.kind == sideGoTo {
		it := m.goToAt[i].item
		m.goTo = nil
		m.openNavItem(it)
	}
	return nil
}

// wrapNonEmpty is text wrapped to width, none for no text.
func wrapNonEmpty(text string, width int) []string {
	if text == "" {
		return nil
	}
	return wrap(text, max(4, width))
}
