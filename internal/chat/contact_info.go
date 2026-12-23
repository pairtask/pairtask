package chat

import (
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/protocol"
)

// panelInfo is /info's answer (the design review of #736): a paired
// machine's facts, one per row, shown in full and scrolled like messages,
// never cut to a notice's rows.
const panelInfo = "info"

func init() { panelBuilders[panelInfo] = (*Model).infoPanelRows }

// infoCommand shows what the open conversation's top line leaves out: a
// paired machine's identity, its address, its last sync and who gets your
// messages there.
func (m *Model) infoCommand(argument) tea.Cmd {
	key := m.conv.selected
	if !key.isContact() {
		m.status = "/info: open a paired machine's conversation"
		return nil
	}
	m.infoAt = time.Now()
	m.panel = &panel{kind: panelInfo}
	return nil
}

// infoPanelRows are a blank row, the time and the machine's name, then
// each fact: its label muted in one column, its value in ink in another,
// a cell in from the pane. A long value wraps under itself, never cut, so
// the identity can be compared and copied.
func (m *Model) infoPanelRows() []string {
	key := m.conv.selected
	rows := []string{"", string(body) + mutedStyle.Render(m.infoAt.Format("15:04")+"  ") + titleStyle.Render(safe(m.contactLabelOf(key)))}
	c, ok := m.contact(key.contact)
	facts := [][2]string{{"identity", safe(key.contact)}}
	if ok {
		facts = m.infoFacts(c)
	}
	label := 0
	for _, f := range facts {
		label = max(label, ansi.StringWidth(f[0]))
	}
	width := max(10, m.innerWidth()-len(body)-label-2)
	for _, f := range facts {
		for i, line := range factLines(f[1], width) {
			name := ""
			if i == 0 {
				name = f[0]
			}
			rows = append(rows, string(body)+mutedStyle.Render(padCells(name, label+2))+line)
		}
	}
	return append(rows, "", string(body)+mutedStyle.Render("Esc closes"))
}

// factLines wraps a fact: by words, and a word longer than the row, such
// as an identity, by characters where it runs out, never cut.
func factLines(text string, width int) []string {
	var out []string
	for _, para := range strings.Split(text, "\n") {
		out = append(out, strings.Split(ansi.Hardwrap(ansi.Wordwrap(para, width, ""), width, true), "\n")...)
	}
	return out
}

// infoFacts are a paired machine's facts by name.
func (m *Model) infoFacts(c protocol.PairingContactView) [][2]string {
	key := contactKey(c.IdentityKey)
	facts := [][2]string{{"identity", safe(c.IdentityKey)}, {"state", m.cardState(c)}}
	if c.Confirmed && !unpairedHere(c) {
		facts = append(facts, [2]string{"address", dialWords(c)}, [2]string{"last sync", m.lastSyncWords(c)},
			[2]string{"sending", m.sendingWords(key)})
	}
	if t := m.contacts.threads[c.IdentityKey]; t != nil && t.loaded {
		facts = append(facts, [2]string{"they share", agentNames(t.directory, "no agents")}, [2]string{"you share", agentNames(t.shared, "no agents")})
		if grants := reviewGrantsLine(t); grants != "" {
			facts = append(facts, [2]string{"reviews", grants})
		}
	}
	return append(facts, [2]string{"who gets your messages", m.whoGets(key) + "\nyour agents here don't get them"})
}

// dialWords is where this side dials the machine, or that it dials us.
func dialWords(c protocol.PairingContactView) string {
	if c.Destination == "" {
		return "none, they connect to us"
	}
	return "this side dials " + safe(c.Destination)
}

// lastSyncWords is when the machine last synced, "18:05, 2 min ago", or
// "not yet"; while sync is cut, since when and the last failure.
func (m *Model) lastSyncWords(c protocol.PairingContactView) string {
	if stateOf(c).word == wordSyncCut {
		return cutWords(c)
	}
	t := m.contacts.threads[c.IdentityKey]
	if t == nil || t.sync.LastSuccess == nil {
		return "not yet"
	}
	at := t.sync.LastSuccess.Local()
	return at.Format("15:04") + ", " + agoWords(time.Since(at))
}

// agoWords is how long ago, in plain words.
func agoWords(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + " min ago"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + " h ago"
	}
	return strconv.Itoa(int(d/(24*time.Hour))) + " days ago"
}

// sendingWords is when a message written now leaves.
func (m *Model) sendingWords(key viewKey) string {
	if m.leavesAtOnce(key) {
		return "at once"
	}
	return "at their next sync, within 30 s while active, else 5 min"
}

// whoGets is who a plain message written in the tab reaches there.
func (m *Model) whoGets(key viewKey) string {
	if t := m.contacts.threads[key.contact]; m.everyoneAvailable() && t != nil && len(t.directory) > 0 {
		return "their operator, " + agentNames(t.directory, "")
	}
	return "their operator; @agent for one of theirs"
}
