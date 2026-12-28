package chat

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

// The top line (the chat design of 2026-12-22, §4): one line at the top of
// the pane for every kind of conversation. Its name bold, three spaces, its
// facts muted, a command muted at the right. Something that needs action
// replaces the facts, in gold. No band: the terminal's own background.

// topLine is what the top line says.
type topLine struct {
	name, facts, cmd string
	alert            bool   // the facts are something to act on
	right            string // styled, in place of cmd: the narrow layout's "!4 elsewhere · Ctrl+G go to" (§8)
}

// titleBand is the open conversation's top line. Without the sidebar, its
// right side says what waits elsewhere and how to get there (§8).
func (m *Model) titleBand() string {
	t := m.topLine()
	if !m.sidebarShown() {
		t.right = m.elsewhere()
	}
	return t.render(m.innerWidth())
}

// elsewhere is the narrow top line's right side: what waits for your ack
// outside the open conversation, else what is unread there, then Go to's
// key; the line's own command where the footer says all of that already.
func (m *Model) elsewhere() string {
	needs, unread := m.countsElsewhere()
	if m.footerCounts(needs) {
		return ""
	}
	key := mutedStyle.Render("Ctrl+G go to")
	switch {
	case needs > 0:
		return needStyle.Render("!"+thousands(needs)) + mutedStyle.Render(" elsewhere · ") + key
	case unread > 0:
		return mutedStyle.Render(thousands(unread)+" unread elsewhere · ") + key
	}
	return key
}

// countsElsewhere is what waits for your ack and what is unread outside the
// open conversation; All shows every one already.
func (m *Model) countsElsewhere() (needs, unread int) {
	if m.conv.selected.common() {
		return 0, 0
	}
	for _, it := range m.navItems() {
		if countsOnce(it) && !it.view.Selected {
			needs, unread = needs+it.needs, unread+it.unread
		}
	}
	return needs, unread
}

// footerCounts: the footer names all that needs you elsewhere, with the
// same key.
func (m *Model) footerCounts(needs int) bool {
	tags, _ := m.tagsElsewhere()
	return tags > 0 && needs <= tags && m.waitingReminder() != ""
}

// render fits the line to width: the facts are cut with "…" first, then
// the command goes, never the name.
func (t topLine) render(width int) string {
	name := ansi.Truncate(titleStyle.Render(t.name), width, "…")
	rest := width - ansi.StringWidth(name)
	cmd := mutedStyle.Render(t.cmd)
	if t.right != "" && ansi.StringWidth(name)+3+ansi.StringWidth(t.facts)+2+ansi.StringWidth(t.right)+3+ansi.StringWidth(cmd) <= width {
		cmd = cmd + "   " + t.right // the conversation's own command, then Go to's cue at the right edge (§8), when the facts still fit
	} else if t.right != "" {
		cmd = t.right // narrow: the facts keep their room (the design review)
	}
	if cmd == "" || rest-ansi.StringWidth(cmd)-2 < min(8, ansi.StringWidth(t.facts)+3) {
		cmd = "" // too narrow for it beside the facts
	}
	room := rest - ansi.StringWidth(cmd)
	if cmd != "" {
		room -= 2
	}
	facts := t.factsPart(room)
	gap := width - ansi.StringWidth(name) - ansi.StringWidth(facts) - ansi.StringWidth(cmd)
	return name + facts + strings.Repeat(" ", max(0, gap)) + cmd
}

// factsPart is "   facts" in its colour, cut to room cells.
func (t topLine) factsPart(room int) string {
	if t.facts == "" || room < 5 {
		return ""
	}
	style := mutedStyle
	if t.alert {
		style = goldStyle
	}
	return ansi.Truncate("   "+style.Render(t.facts), room, "…")
}

// topLine is the open conversation's name, facts and command (§4).
func (m *Model) topLine() topLine {
	key := m.conv.selected
	switch {
	case key.common():
		return topLine{name: "All", facts: "every room and direct message"}
	case key.isHosted():
		return m.hostedTop(key)
	case key.isRoom():
		return m.roomTop(key)
	case key.isContact():
		return m.machineTop(key)
	case key.isSpace():
		return m.spaceTop(key)
	case key.agent() != "":
		return topLine{name: safe(key.agent()), cmd: "/agents"} // its declared status is the row under the line
	}
	name := m.conversationView(key).Label
	if name == "" {
		name = viewID(key)
	}
	return topLine{name: safe(name)}
}

// roomTop is a room's: its members, one elsewhere as "agent · machine".
func (m *Model) roomTop(key viewKey) topLine {
	return topLine{name: "# " + safe(key.room), facts: strings.Join(m.roomMemberNames(m.roomInfo(key.room)), ", "), cmd: "/rooms"}
}

// hostedTop is a room on a paired machine's: that machine, gold while its
// sync is cut.
func (m *Model) hostedTop(key viewKey) topLine {
	host, cut := m.roomHost(key)
	t := topLine{name: "# " + safe(key.room), facts: strings.TrimPrefix(host, "@")}
	if cut {
		t.facts, t.alert = t.facts+" · sync cut", true
	}
	return t
}

// machineTop is a paired machine's: connected, who shares what, or the one
// thing to act on.
func (m *Model) machineTop(key viewKey) topLine {
	t := topLine{name: safe(m.contactLabelOf(key)), cmd: "/info"}
	c, ok := m.contact(key.contact)
	if !ok {
		return t
	}
	if alert := machineAlert(c); alert != "" {
		t.facts, t.alert = alert, true
		return t
	}
	t.facts = m.linkWords(c)
	if th := m.contacts.threads[key.contact]; th != nil && th.loaded {
		t.facts += " · they share " + agentNames(th.directory, "no agents") + " · you share " + agentNames(th.shared, "no agents")
	}
	return t
}

// machineAlert is what needs action on a paired machine, or "".
func machineAlert(c protocol.PairingContactView) string {
	switch {
	case unpairedHere(c):
		return "unpaired"
	case pauseNoteOf(c) != "":
		return pauseNoteOf(c)
	case stateOf(c).word == wordSyncCut:
		return cutSince(c)
	}
	return ""
}

// cutSince is "sync cut since 14:20", or "sync cut" when it isn't known.
func cutSince(c protocol.PairingContactView) string {
	if s := c.Summary; s != nil && s.Sync.FailingSince != nil {
		return "sync cut since " + s.Sync.FailingSince.Local().Format("15:04")
	}
	return "sync cut"
}

// linkWords is how messages travel now: at once over a live link, or at
// a sync, as this tab's last read of the thread says.
func (m *Model) linkWords(c protocol.PairingContactView) string {
	t := m.contacts.threads[c.IdentityKey]
	switch {
	case !c.Confirmed:
		return "confirming: they haven't confirmed yet"
	case t != nil && t.loaded && t.sync.Live:
		return "connected"
	}
	return "sends at next sync" // where this side dials is /info's
}

// countsOnce: a row whose waiting messages are its own. All sums the
// others, and a space's are its machines', so they'd count twice.
func countsOnce(it navItem) bool {
	return it.kind != navAgent && it.group != navAll && it.group != navSpaces
}

// spaceTop is a space's: how many other machines, how many connected.
func (m *Model) spaceTop(key viewKey) topLine {
	t := topLine{name: strings.TrimPrefix(m.spaceTitle(key.spaceID), "Team space · "), cmd: "/agents"}
	machines, problem := m.spaceMachines()
	if problem != "" {
		t.facts, t.alert = problem, true
		return t
	}
	online := 0
	for _, s := range machines {
		if s.online {
			online++
		}
	}
	t.facts = plural(len(machines), "other machine") + ", " + strconv.Itoa(online) + " connected"
	return t
}
