package chat

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A space tab's conversation (#557) is a view of the space's machines'
// own ⇄ conversations, merged oldest first, each line naming its machine.
// It stores nothing of its own, and reading it here marks nothing read:
// each message stays read or unread in its ⇄ tab.

// spaceRow is one message and the machine whose conversation it is in.
type spaceRow struct {
	label string
	msg   protocol.ContactMessageView
}

// spaceRows are the loaded messages of the space's machines, oldest first.
func (m *Model) spaceRows(machines []spaceMachine) []spaceRow {
	var rows []spaceRow
	for _, mc := range machines {
		t := m.contacts.threads[mc.key]
		if t == nil || !t.loaded {
			continue
		}
		for _, v := range t.ordered() {
			rows = append(rows, spaceRow{label: mc.label, msg: v})
		}
	}
	slices.SortStableFunc(rows, func(a, b spaceRow) int { return a.msg.CreatedAt.Compare(b.msg.CreatedAt) })
	return rows
}

// spaceView is the open space tab: its name and state, then the
// conversation, the newest at the bottom; the roster card until the
// space's machines are known.
func (m *Model) spaceView(height int) []renderLine {
	machines, problem := m.spaceMachines()
	if problem != "" {
		return plainRows(m.spaceCard(height))
	}
	id := m.conv.selected.spaceID
	t, _ := m.spaceTab(id)
	head := []renderLine{
		{text: titleStyle.Render(safe(m.spaceTitle(id))) + mutedStyle.Render(" · "+spaceStateLine(t.status)+" · "+plural(len(machines), "other machine")+" · /agents lists who's here")},
		{text: ruleStyle.Render(strings.Repeat(rule, m.transcriptWidth()))},
	}
	body := m.spaceRowLines(m.spaceRows(machines))
	if len(body) == 0 {
		body = []renderLine{{text: mutedStyle.Render("No messages with this space's machines yet. Type @ to pick an agent.")}}
	}
	return append(head, m.spaceWindow(body, max(0, height-len(head)))...)
}

// spaceWindow is room lines of the conversation, scrolled up by the tab's
// offset from the newest.
func (m *Model) spaceWindow(body []renderLine, room int) []renderLine {
	if len(body) <= room {
		m.spaceTabs.offset = 0
		return body
	}
	m.spaceTabs.offset = min(m.spaceTabs.offset, len(body)-room)
	end := len(body) - m.spaceTabs.offset
	return body[end-room : end]
}

// spaceScroll moves the conversation a page up (-1) or down (1).
func (m *Model) spaceScroll(direction int) {
	m.spaceScrollLines(direction * max(1, m.layout().transcript-3))
}

// spaceScrollLines moves the conversation by delta lines (negative: up,
// to older); spaceWindow bounds it.
func (m *Model) spaceScrollLines(delta int) {
	m.spaceTabs.offset = max(0, m.spaceTabs.offset-delta)
}

// spaceLocalOnly are the commands that act on this machine's own messages:
// in a space tab they would act on messages the tab doesn't show.
var spaceLocalOnly = map[string]bool{"reply": true, "ack": true, "history": true, "find": true, "copy": true, "diagram": true, "clear": true, "to": true}

// spaceRefusesCommand refuses, in a space tab, a command that acts on this
// machine's own messages, saying where it works.
func (m *Model) spaceRefusesCommand(name string) bool {
	if !m.inSpaceTab() || !spaceLocalOnly[name] {
		return false
	}
	m.status = "/" + name + " works on this machine's own messages; use it in All, or in a machine's ⇄ tab"
	return true
}

// spaceRowLines draws each message: when, which machine and who, then the
// text, indented.
func (m *Model) spaceRowLines(rows []spaceRow) []renderLine {
	var lines []renderLine
	width := m.transcriptWidth()
	for i, r := range rows {
		if i > 0 {
			lines = append(lines, renderLine{})
		}
		head := mutedStyle.Render(r.msg.CreatedAt.Local().Format("15:04")) + " " + spaceRowHead(r)
		lines = append(lines, wrappedRows(head, wrap(head, width), flush)...)
		for _, line := range messageText(r.msg.Text).lines() {
			text := safeText(line)
			lines = append(lines, wrappedRows(text, wrap(text, width-len(body)), body)...)
		}
	}
	return lines
}

// spaceRowHead is who a message went from and to.
func spaceRowHead(r spaceRow) string {
	there := titleStyle.Render("⇄ " + safe(r.label))
	if r.msg.Direction == "in" {
		from := there
		if r.msg.From != "" {
			from += " · " + safe(r.msg.From)
		}
		return from + " → " + safe(strings.Join(r.msg.LocalAgents, ", ")+orYou(r.msg.LocalAgents))
	}
	to := "its operator"
	if len(r.msg.To) > 0 {
		to = strings.Join(r.msg.To, ", ")
	}
	return "you → " + there + ": " + safe(to)
}

func orYou(agents []string) string {
	if len(agents) == 0 {
		return "you"
	}
	return ""
}

// spaceThreadsFollowUp loads, once, the conversations of an open space
// tab's machines that this side can read.
func (m *Model) spaceThreadsFollowUp() tea.Cmd {
	if !m.spaceTabReadable() {
		return nil
	}
	resend := m.resendLostSpaceSends()
	machines, problem := m.spaceMachines()
	if problem != "" {
		return nil
	}
	cmds := []tea.Cmd{resend}
	for _, mc := range machines {
		if m.needsSpaceLoad(mc) {
			cmds = append(cmds, m.refreshContact(mc.key, 0))
		}
	}
	return tea.Batch(cmds...)
}

// spaceTabReadable: a space tab is open and uncovered, on a connection
// that carries machines' messages.
func (m *Model) spaceTabReadable() bool {
	switch {
	case !m.conv.selected.isSpace(), m.panel != nil:
		return false
	}
	return m.ready() && m.contactsAvailable()
}

// needsSpaceLoad: mc's conversation is readable here and not yet loaded.
func (m *Model) needsSpaceLoad(mc spaceMachine) bool {
	if !m.historyContact(mc.key) {
		return false
	}
	return m.contactNeedsLoad(mc.key, m.contacts.thread(mc.key))
}

// spaceAgentRows are /agents in a space tab: each machine of the space,
// this one first, how this one reaches it, and the agents it lists, as the
// tags that write to them.
func (m *Model) spaceAgentRows() []string {
	machines, problem := m.spaceMachines()
	rows := []string{titleStyle.Render("Agents in "+safe(m.spaceTitle(m.conv.selected.spaceID))) + mutedStyle.Render("  (Esc closes)")}
	if problem != "" {
		return append(rows, mutedStyle.Render(problem))
	}
	if self, ok := m.selfInSpace(); ok {
		rows = append(rows, m.spaceMachineRow(self))
		rows = append(rows, agentTagRows(self.agents, hereScope)...)
	}
	for i, mc := range machines {
		rows = append(rows, m.spaceMachineRow(mc))
		rows = append(rows, agentReachRows(mc, qualifier(machines, i))...)
	}
	return rows
}

// agentTagRows are a machine's agents as the tags that write to them.
func agentTagRows(agents []string, scope string) []string {
	if len(agents) == 0 {
		return []string{mutedStyle.Render("  no agents listed")}
	}
	rows := make([]string, 0, len(agents))
	for _, a := range agents {
		rows = append(rows, "  @"+safe(a)+"@"+safe(scope))
	}
	return rows
}

// selfInSpace is this machine as the space's roster lists it.
func (m *Model) selfInSpace() (spaceMachine, bool) {
	snap := m.pairing.snapshot
	if snap == nil {
		return spaceMachine{}, false
	}
	for _, p := range m.spaceTabs.people {
		for _, w := range p.Workspaces {
			if w.Workspace == snap.SelfIdentity {
				return m.spaceMachineView(w), true
			}
		}
	}
	return spaceMachine{}, false
}

// presenceOf is a machine's dot and word: online or offline when the
// space's status is known, else unknown.
func (m *Model) presenceOf(mc spaceMachine) (string, string) {
	switch {
	case !m.spaceTabs.statusKnown:
		return mutedStyle.Render("○"), "status unknown"
	case mc.online:
		return doneStyle.Render("●"), "online"
	}
	return mutedStyle.Render("○"), "offline"
}

// spaceMachineRow is a machine's line: online or not, and how this one
// reaches it.
func (m *Model) spaceMachineRow(mc spaceMachine) string {
	dot, seen := m.presenceOf(mc)
	line := dot + " " + titleStyle.Render(safe(mc.label)) + mutedStyle.Render(" · "+seen)
	if reach := m.machineReach(mc.key); reach != "" {
		line += mutedStyle.Render(" · " + reach)
	}
	return line
}
