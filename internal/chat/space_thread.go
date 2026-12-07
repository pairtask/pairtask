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
func (m *Model) spaceView(height int) []string {
	machines, problem := m.spaceMachines()
	if problem != "" {
		return m.spaceCard(height)
	}
	id := m.conv.selected.spaceID
	t, _ := m.spaceTab(id)
	head := []string{titleStyle.Render(safe(m.spaceTitle(id))) + mutedStyle.Render(" · "+spaceStateLine(t.status)+" · "+plural(len(machines), "other machine")+" · /agents lists who's here"),
		ruleStyle.Render(strings.Repeat(rule, m.transcriptWidth()))}
	body := m.spaceRowLines(m.spaceRows(machines))
	if len(body) == 0 {
		body = []string{mutedStyle.Render("No messages with this space's machines yet. Type @ to pick an agent.")}
	}
	room := max(0, height-len(head))
	if len(body) > room {
		body = body[len(body)-room:]
	}
	return append(head, body...)
}

// spaceRowLines draws each message: when, which machine and who, then the
// text, indented.
func (m *Model) spaceRowLines(rows []spaceRow) []string {
	var lines []string
	width := m.transcriptWidth()
	for i, r := range rows {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, wrap(mutedStyle.Render(r.msg.CreatedAt.Local().Format("15:04"))+" "+spaceRowHead(r), width)...)
		for _, part := range wrap(safe(r.msg.Text), width-2) {
			lines = append(lines, "  "+part)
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
	machines, problem := m.spaceMachines()
	if problem != "" {
		return nil
	}
	var cmds []tea.Cmd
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
		rows = append(rows, agentTagRows(mc.agents, qualifier(machines, i))...)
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
				return spaceMachine{key: w.Workspace, name: m.spaceMachineName(w), label: m.spaceMachineLabel(w), agents: spaceAgentNames(w.Agents), online: w.Online}, true
			}
		}
	}
	return spaceMachine{}, false
}

// spaceMachineRow is a machine's line: online or not, and how this one
// reaches it.
func (m *Model) spaceMachineRow(mc spaceMachine) string {
	dot, seen := mutedStyle.Render("○"), "offline"
	if mc.online {
		dot, seen = doneStyle.Render("●"), "online"
	}
	line := dot + " " + titleStyle.Render(safe(mc.label)) + mutedStyle.Render(" · "+seen)
	if reach := m.machineReach(mc.key); reach != "" {
		line += mutedStyle.Render(" · " + reach)
	}
	return line
}
