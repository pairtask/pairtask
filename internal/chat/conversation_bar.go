package chat

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// barMaxRows bounds the conversation bar; beyond it, "+N more" stands for the
// tabs that don't fit, and the selected tab always shows.
const barMaxRows = 8

// conversationViews lists the bar for the state view: All, then the
// directory in order, hidden conversations included and marked.
func (m *Model) conversationViews() []ConversationView {
	entries := m.conversationEntries()
	out := make([]ConversationView, len(entries))
	for i, e := range entries {
		out[i] = e.view
	}
	return out
}

// conversationEntry is a conversation's key and its view.
type conversationEntry struct {
	key  viewKey
	view ConversationView
}

// conversationEntries are All, then each conversation in bar order, with
// the positions number keys reach.
func (m *Model) conversationEntries() []conversationEntry {
	m.refreshDirectory()
	out := []conversationEntry{{key: allKey, view: ConversationView{All: true, Position: 1, Unread: m.unreadIn(allKey), Selected: m.conv.selected.common(), Draft: m.savedDraft(allKey)}}}
	position := 1
	for _, key := range m.conv.order {
		v := m.conversationView(key)
		if !v.Hidden {
			position++
			v.Position = position
		}
		out = append(out, conversationEntry{key: key, view: v})
	}
	return out
}

func (m *Model) conversationView(key viewKey) ConversationView {
	v := ConversationView{ID: viewID(key), Group: key.group(), Hidden: m.conv.hidden[key], Unread: m.unreadIn(key),
		Selected: m.conv.selected == key, Draft: m.savedDraft(key), Contact: key.contact}
	switch {
	case key.isSpace():
		v.Label = m.spaceTitle(key.spaceID)
	case key.isHosted():
		v.Label = m.hostedTabLabel(key)
		v.Unread = m.hostedUnread(key)
	case key.isContact() && m.pendingPairing(key) != notPending:
		v.Label = "⇄ " + safe(m.contactLabelOf(key)) + " · " + m.pendingPairing(key).words()
		v.Pending = true
	case key.isContact():
		v.Label = "⇄ " + safe(m.contactLabelOf(key)) + m.unpairedTab(key.contact) + m.heldTab(key.contact)
		if m.contactAcksAvailable() {
			v.Unread = m.ackSummary(key.contact).Unacked
		}
	}
	return v
}

// viewID is a conversation's ID in the state view: the agent ID of a 1:1, or
// the raw member IDs of a group joined by ", ".
func viewID(key viewKey) string {
	if key.isSpace() {
		return "space:" + key.spaceID
	}
	if key.isContact() {
		return key.label() // "⇄ workspace …" or "#room · workspace"; never a valid agent ID
	}
	if key.isRoom() {
		return key.label() // "#room"; never a valid agent ID
	}
	if key.isGroup() {
		return strings.Join(key.group(), ", ")
	}
	return key.agent()
}

// selectedID is the selected conversation's ID in the state view.
func (m *Model) selectedID() string { return viewID(m.conv.selected) }

// hiddenCounts are the hidden conversations and their unread messages.
func (m *Model) hiddenCounts() (views, unread int) {
	for key := range m.conv.hidden {
		views++
		unread += m.unreadIn(key)
	}
	return views, unread
}

// barTab is one rendered tab and its display width.
type barTab struct {
	text     string
	width    int
	selected bool
}

// barTabs is the top strip: the nav's top-level items in its order and
// with its numbers, a dim "│" between groups (the home desktop's narrow
// strip, 2026-12-08). Agents on other machines and a space's hosts aren't
// in it; it wraps rather than leave any item out.
func (m *Model) barTabs() []barTab {
	var tabs []barTab
	group := navAll
	for _, it := range m.navItems() {
		if it.depth > 0 {
			continue
		}
		if it.group != group {
			group = it.group
			tabs = append(tabs, barTab{text: ruleStyle.Render("│") + " ", width: 2})
		}
		tabs = append(tabs, m.stripTab(it))
	}
	return tabs
}

// stripTab is one item of the strip: its number dim, then "All •3 !2",
// "#room •1", an agent's name, "● machine" or "◇ space".
func (m *Model) stripTab(it navItem) barTab {
	label := m.stripLabel(it)
	counts := it.counts()
	if counts != "" {
		counts = " " + counts
	}
	num := strconv.Itoa(it.num)
	text := mutedStyle.Render(num) + " " + label + counts + " "
	if it.view.Selected {
		text = pickStyle.Render(num+" "+ansi.Strip(label)) + pickStyle.Bold(true).Render(ansi.Strip(counts)) + " "
	}
	return barTab{text: text, width: ansi.StringWidth(text), selected: it.view.Selected}
}

func (m *Model) stripLabel(it navItem) string {
	switch it.group {
	case navAll:
		return titleStyle.Render("All")
	case navRooms:
		if it.asideCut { // why it is quiet, where you type (#673)
			return "#" + it.name + " " + navAway.Render(it.aside+" · sync cut")
		}
		if it.aside != "" { // a room on a paired machine, apart from one here of the same name (#673)
			return "#" + it.name + " " + mutedStyle.Render(it.aside)
		}
		return "#" + it.name
	case navHere:
		return agentNameStyle(it.name).Render(it.name)
	}
	return toneStyle(it.tone).Render(it.glyph) + " " + it.name
}

func renderTab(c ConversationView) barTab {
	name, style := "All", titleStyle
	if !c.All {
		name, style = safe(c.ID), agentStyle(c.ID)
	}
	if c.Label != "" {
		name = c.Label
	}
	label := strconv.Itoa(c.Position) + " " + name
	badge := ""
	if c.Unread > 0 {
		badge = " •" + strconv.Itoa(c.Unread)
	}
	text := " " + style.Render(label) + everyoneStyle.Render(badge) + " "
	if c.Contact != "" {
		// A paired workspace's tab sits on the slate band (#313), its badge
		// in the band's warning colour.
		text = pairedTab.Render(" "+label) + pairedBadge.Render(badge+" ")
	}
	if c.Pending {
		text = " " + mutedStyle.Render(label) + " " // dimmed, off the band (#557)
	}
	if c.Selected {
		// The selected tab is the selection band with explicit colours, the
		// badge bold inside it; never reverse video.
		text = pickStyle.Render(" "+label) + pickStyle.Bold(true).Render(badge+" ")
	}
	return barTab{text: text, width: ansi.StringWidth(text), selected: c.Selected}
}

// barLines lays the tabs out on at most rows lines of the width. Tabs that
// don't fit are counted as "+N more", the selected tab is always shown, and
// the hidden-conversation summary always ends the bar.
func (m *Model) barLines(rows int) []string {
	return packTabs(m.barTabs(), m.barTail(), max(1, rows), m.width)
}

// barNeed is how many rows the bar needs at most, up to barMaxRows.
func (m *Model) barNeed() int {
	return len(m.barLines(barMaxRows))
}

// barTail is what always ends the bar: the hidden summary, if any.
func (m *Model) barTail() []barTab {
	hidden, unread := m.hiddenCounts()
	if hidden == 0 {
		return nil
	}
	summary := " " + ruleStyle.Render(strconv.Itoa(hidden)+" hidden · "+strconv.Itoa(unread)+" unread") + " "
	return []barTab{{text: summary, width: ansi.StringWidth(summary)}}
}

// packTabs fills lines greedily, then the tail. When everything needs more
// than rows lines, the fewest tabs are dropped so that the kept tabs, a
// "+N more" marker and the tail fit; a selected tab that would be dropped
// takes the place of the last kept one.
func packTabs(tabs, tail []barTab, rows, width int) []string {
	all := append(append([]barTab{}, tabs...), tail...)
	if lines := pack(all, width); len(lines) <= rows {
		return render(lines)
	}
	for fit := len(tabs) - 1; fit >= 0; fit-- {
		kept := keepSelected(tabs, fit)
		row := append(append(kept, moreTab(len(tabs)-len(kept))), tail...)
		if lines := pack(row, width); len(lines) <= rows || fit == 0 {
			return render(lines[:min(len(lines), rows)])
		}
	}
	return nil
}

// keepSelected is the first fit tabs, with the selected tab swapped in for
// the last one when it lies beyond them.
func keepSelected(tabs []barTab, fit int) []barTab {
	kept := append([]barTab{}, tabs[:fit]...)
	for _, t := range tabs[fit:] {
		if t.selected && fit > 0 {
			kept[fit-1] = t
		}
	}
	return kept
}

func moreTab(n int) barTab {
	text := " " + ruleStyle.Render("+"+strconv.Itoa(n)+" more") + " "
	return barTab{text: text, width: ansi.StringWidth(text)}
}

// pack groups tabs into lines no wider than width; a tab wider than the
// line gets a line of its own and is cut on render.
func pack(tabs []barTab, width int) [][]barTab {
	var lines [][]barTab
	var line []barTab
	used := 0
	for _, t := range tabs {
		if len(line) > 0 && used+t.width > width {
			lines, line, used = append(lines, line), nil, 0
		}
		line, used = append(line, t), used+t.width
	}
	if len(line) > 0 {
		lines = append(lines, line)
	}
	return lines
}

func render(lines [][]barTab) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		var b strings.Builder
		for _, t := range line {
			b.WriteString(t.text)
		}
		out[i] = b.String()
	}
	return out
}
