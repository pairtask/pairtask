package chat

import (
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
// each fact, muted, a cell in from the pane; a long one wraps, never cut,
// so the identity can be compared and copied.
func (m *Model) infoPanelRows() []string {
	key := m.conv.selected
	rows := []string{"", string(body) + mutedStyle.Render(m.infoAt.Format("15:04")+"  ") + titleStyle.Render(safe(m.contactLabelOf(key)))}
	c, ok := m.contact(key.contact)
	facts := [][2]string{{"identity", safe(key.contact)}}
	if ok {
		facts = m.infoFacts(c)
	}
	width := max(10, m.innerWidth()-len(body)-2) // its continuation rows sit two cells further in
	for _, f := range facts {
		for i, line := range factLines(f[0]+"  "+f[1], width) {
			if i > 0 {
				line = "  " + line
			}
			rows = append(rows, string(body)+mutedStyle.Render(line))
		}
	}
	return append(rows, "", string(body)+mutedStyle.Render("Esc closes"))
}

// factLines wraps a fact: by words, and a word longer than the row, such
// as an identity, by characters where it runs out, never cut.
func factLines(text string, width int) []string {
	return strings.Split(ansi.Hardwrap(ansi.Wordwrap(text, width, ""), width, true), "\n")
}

// infoFacts are a paired machine's facts by name.
func (m *Model) infoFacts(c protocol.PairingContactView) [][2]string {
	key := contactKey(c.IdentityKey)
	facts := [][2]string{{"identity", safe(c.IdentityKey)}, {"state", m.cardState(c)}}
	if c.Confirmed && !unpairedHere(c) {
		facts = append(facts, [2]string{"address", m.dialWords(c)}, [2]string{"last sync", m.lastSyncWords(c)},
			[2]string{"sending", m.departureNote(key)})
	}
	if t := m.contacts.threads[c.IdentityKey]; t != nil && t.loaded {
		facts = append(facts, [2]string{"they share", agentNames(t.directory, "no agents")}, [2]string{"you share", agentNames(t.shared, "no agents")})
		if grants := reviewGrantsLine(t); grants != "" {
			facts = append(facts, [2]string{"reviews", grants})
		}
	}
	return append(facts, [2]string{"who gets your messages", m.whoGets(key)})
}

// dialWords is where this side dials the machine, or that it waits to be
// dialed.
func (m *Model) dialWords(c protocol.PairingContactView) string {
	if c.Destination == "" {
		return "none: this side waits to be dialed"
	}
	return "this side dials " + safe(c.Destination)
}

// lastSyncWords is when the machine last synced, and the last failure.
func (m *Model) lastSyncWords(c protocol.PairingContactView) string {
	if stateOf(c).word == wordSyncCut {
		return cutWords(c)
	}
	return m.syncLine(c.IdentityKey)
}

// whoGets is who a plain message written in the tab reaches there.
func (m *Model) whoGets(key viewKey) string {
	name := safe(m.contactLabelOf(key))
	if t := m.contacts.threads[key.contact]; m.everyoneAvailable() && t != nil && len(t.directory) > 0 {
		return "everyone on " + name + ": their operator and " + agentNames(t.directory, "") + "; your agents here don't get it"
	}
	return name + "'s operator; @agent for one of theirs; your agents here don't get it"
}
