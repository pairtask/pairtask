package chat

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/google/uuid"

	"charm.land/lipgloss/v2"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Agents across paired workspaces (#222), in a contact's ⇄ tab: a draft
// starting with @agent words goes to those agents of the contact instead
// of its operator, and /pair share or unshare decides which agents here
// the contact may message. Agent names a contact sent are shown escaped,
// like its text.

const (
	kindContactShare = "contact share"
	pairShare        = protocol.ContactOpShare
	pairUnshare      = protocol.ContactOpUnshare
)

// routingAvailable: the broker routes contact messages to and from agents.
func (m *Model) routingAvailable() bool {
	return m.session.HasCapability(protocol.CapabilityContactRouting)
}

// sharesAgents: /pair share and unshare name agents after the verb.
func (f pairWords) sharesAgents() bool { return f[0] == pairShare || f[0] == pairUnshare }

// address is a draft's recipients and text: the contact's agents named by
// its leading @agent words, then the rest; with none, the whole draft goes
// to the contact's operator as written.
type address struct {
	to   []string
	text string
	// here and operatorHere are this side's agents and operator the draft
	// tags (#278), theirOperator that it names their operator; problem is
	// why it is held, once resolved.
	here          []string
	operatorHere  bool
	theirOperator bool
	problem       string
	// everyone: to their operator beside the agents in to (#663).
	everyone bool
}

func contactAddress(draft string) address {
	var to []string
	rest := strings.TrimLeft(draft, " ")
	for strings.HasPrefix(rest, "@") {
		word, after, _ := strings.Cut(rest, " ")
		to = append(to, strings.TrimPrefix(word, "@"))
		rest = strings.TrimLeft(after, " ")
	}
	if len(to) == 0 {
		return address{text: draft}
	}
	return address{to: to, text: rest}
}

// addressProblem is why an addressed draft can't be sent, or "".
func (m *Model) addressProblem(a address) string {
	if problem := m.localOnlyProblem(a); problem != "" {
		return problem
	}
	switch {
	case a.onlyHomeTags():
		return "write the message after the @tags"
	case len(a.to) == 0:
		return ""
	case !m.routingAvailable():
		return "this broker can't send to a workspace's agents; upgrade it"
	case strings.TrimSpace(a.text) == "":
		return "write the message after the @agents"
	case protocol.ValidateContactRequest(protocol.Message{ContactOp: protocol.ContactOpSend, ContactKey: "sha256:" + strings.Repeat("0", 64),
		MessageID: "check", ContactText: a.text, ContactTo: a.to}) != nil:
		return "@ names up to 64 distinct agents of that workspace"
	}
	return ""
}

// shareCommand is /pair share or unshare in a contact's tab: the agents
// named here, or * for all, may message that workspace's side, or no more.
func (m *Model) shareCommand(fields pairWords) tea.Cmd {
	key := m.conv.selected
	switch {
	case !m.routingAvailable():
		m.status = "this broker can't share agents with a workspace; upgrade it"
		return nil
	case !key.isContact():
		m.status = "open the workspace's ⇄ tab, then /pair " + fields[0]
		return nil
	case !m.confirmedContact(key.contact):
		m.status = contactConfirming
		return nil
	}
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: fields[0], ContactKey: key.contact,
		MessageID: uuid.NewString(), ContactAgents: sharedAgents(fields[1:])}
	m.status = fields[0] + "…"
	m.startCard(&actionCard{id: msg.MessageID, kind: cardKind(fields[0]), conv: key, contact: key.contact, agents: msg.ContactAgents,
		at: m.opts.Now()})
	return tea.Batch(m.bumpCardReads(), m.request(kindContactShare, msg, key.contact, fields[0], msg.MessageID)) // a new card fences older reads
}

// contactShareResult shows what is shared now.
func (m *Model) contactShareResult(req pendingRequest, resp protocol.Message) tea.Cmd {
	contact, verb := req.ids[0], req.ids[1]
	c := m.requestCard(req)
	if !pageFor(resp, contact) {
		m.status = verb + " refused: " + refusalReason(resp)
		if c != nil {
			c.failure = refusalReason(resp)
		}
		return nil
	}
	t := m.contacts.thread(contact)
	t.shared, t.grants = resp.ContactPage.Shared, resp.ContactPage.ReviewGrants
	t.takeDirectory(resp.ContactPage.Directory)
	m.heldIfMoved(contactKey(contact), t)
	m.directoryChanged(contact)
	t.merge(resp.ContactPage.Messages)
	if c != nil {
		m.shareSaved(c, resp.ContactPage)
	}
	m.status = verb + " saved here · shared with this workspace: " + agentNames(t.shared, "no agents")
	return nil
}

// requestCard is the card of the action a request made, if it made one.
func (m *Model) requestCard(req pendingRequest) *actionCard {
	if len(req.ids) < 3 {
		return nil
	}
	return m.card(req.ids[2])
}

// sharingLine is what each side shares, for the contact's card.
func sharingLine(t *contactThread, cut bool) string {
	if t == nil || !t.loaded {
		return ""
	}
	ours := "you share " + agentNames(t.shared, "no agents (/pair share AGENT)")
	if cut {
		return ours + " · " + agentNamesAtLastSync(t.directory)
	}
	return ours + " · they share " + agentNames(t.directory, "none") + " · @agent text writes to theirs"
}

func agentNamesAtLastSync(directory []string) string {
	if len(directory) == 0 {
		return "their sharing is not confirmed"
	}
	return "their last known agents: " + agentNames(directory, "")
}

// agentNames is a list of agents, escaped, or none when empty.
func agentNames(agents []string, none string) string {
	if len(agents) == 0 {
		return none
	}
	names := make([]string, len(agents))
	for i, a := range agents {
		names[i] = safe(a)
	}
	return strings.Join(names, ", ")
}

// workspaceTagCells bounds the workspace a remote agent's label names.
const workspaceTagCells = 24

// workspaceLabel is a paired workspace as its agents' labels name it,
// already escaped and bounded.
type workspaceLabel string

// workspaceTag is what this side calls a paired workspace, else its short
// key, escaped and cut to workspaceTagCells with a visible ellipsis: never
// its address, which moves.
func workspaceTag(c protocol.PairingContactView) workspaceLabel {
	name := workspaceName(c)
	if name == "" {
		name = protocol.ShortKey(c.IdentityKey)
	}
	return workspaceLabel(ansi.Truncate(safe(name), workspaceTagCells, "…"))
}

// theirAgents are the contact's agents as AGENT@WORKSPACE, so they never
// read as this side's.
func theirAgents(agents []string, ws workspaceLabel) string {
	names := make([]string, len(agents))
	for i, a := range agents {
		names[i] = safe(a) + "@" + string(ws)
	}
	return strings.Join(names, ", ")
}

// localOnlyProblem says why a draft can't go, once the contact said what it
// shares: it names an agent of this workspace's the contact doesn't share,
// and a ⇄ tab writes only to that workspace. A name on both sides is theirs
// here. "" when there is no such agent.
func (m *Model) localOnlyProblem(a address) string {
	t := m.contacts.threads[m.conv.selected.contact]
	if t == nil || !t.dirKnown {
		return ""
	}
	for _, name := range a.to {
		ours := func(p protocol.AgentPresence) bool { return p.AgentID == name }
		if slices.ContainsFunc(m.agents.list, ours) && !slices.Contains(t.directory, name) {
			return safe(name) + " is your agent here; this tab writes to " + safe(m.contactTitle(m.conv.selected)) + ". Send it in * instead"
		}
	}
	return ""
}

// recipientSegments is who a ⇄ tab's draft goes to: that workspace's
// operator, or the agents of theirs it starts with, and any tagged here; or
// why it is held; or, while a leading tag is unfinished, that it is being
// written (#327). Never the agents here untagged.
func (m *Model) recipientSegments(key viewKey) []hintSegment {
	if segs, ok := m.modeSegments(key); ok {
		return segs
	}
	if word, editing := m.editingTag(); editing {
		return editingSegments(word)
	}
	if m.everyoneAvailable() {
		return m.everyoneSegments(key)
	}
	ws := safe(m.contactTitle(key))
	a := m.resolveAddress(contactAddress(m.compose.editor.Value()))
	if problem := m.heldProblem(a); problem != "" {
		return []hintSegment{{"✗ " + problem, blockedStyle}}
	}
	segs := []hintSegment{{"→ " + safe(m.contactLabelOf(key)) + "'s operator", lipgloss.NewStyle()}}
	if len(a.to) > 0 { // "to claude-code · Office" (§7); ws stays the address in agent@ws
		named := make([]string, len(a.to))
		for i, name := range a.to {
			named[i] = safe(name)
		}
		segs = []hintSegment{{"→ " + strings.Join(named, ", "), lipgloss.NewStyle()}, {" · " + ws, mutedStyle}}
	}
	if a.homeTagged() {
		return append(segs, hintSegment{" · ", mutedStyle}, hintSegment{homeScope(a), everyoneStyle})
	}
	return append(segs, hintSegment{" · your agents here won't get it", mutedStyle})
}

// heldProblem is why the resolved draft is held, or "".
func (m *Model) heldProblem(a address) string {
	if a.problem != "" {
		return a.problem
	}
	return m.localOnlyProblem(a)
}
