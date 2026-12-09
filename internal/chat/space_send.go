package chat

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Sending from a space tab: one contact send per tagged machine, each
// fixed when the draft is sent (its ID, text, recipients and seal) and
// never rebuilt, and every one checked before any goes. Ours that the
// draft tags ride on the first send only, so they get one copy. What one
// space's draft sent is kept for that space alone. A send the broker
// refused is tried again, unchanged, only when the operator presses Enter
// on the same draft, and only to a machine the current roster still lets
// this one message. A send whose answer was lost waits for the space's
// roster to be read again, then goes again unchanged, or stays unknown if
// the machine can no longer be messaged. The draft, open or saved, clears
// once every machine took it.

const kindSpaceSend = "space send"

func init() { responseHandlers[kindSpaceSend] = (*Model).spaceSendResult }

// Space send states.
const (
	spaceSendPending  = "pending"
	spaceSendAccepted = "accepted"
	spaceSendRefused  = "refused"
	spaceSendUnknown  = "unknown" // the answer was lost and it may not be sent again
)

// spaceOp is one machine's send.
type spaceOp struct {
	contactOp
	label, state, reason string
}

// spaceSendState is the sends one space draft made.
type spaceSendState struct {
	space, draft string
	ops          []*spaceOp
}

func (s *spaceSendState) find(id string) *spaceOp {
	for _, op := range s.ops {
		if op.msg.MessageID == id {
			return op
		}
	}
	return nil
}

func (s *spaceSendState) count(state string) int {
	n := 0
	for _, op := range s.ops {
		if op.state == state {
			n++
		}
	}
	return n
}

// spaceSubmit sends the open space tab's draft, or tries the refused
// sends of the same draft again.
func (m *Model) spaceSubmit() tea.Cmd {
	draft := m.compose.editor.Value()
	if problem := m.spaceSendProblem(); problem != "" {
		m.status = problem
		return nil
	}
	if s := m.spaceSends[m.conv.selected.spaceID]; s != nil && s.draft == draft {
		return m.retrySpaceSends(s)
	}
	s, problem := m.buildSpaceSends(draft)
	if problem != "" {
		m.status = problem
		return nil
	}
	m.spaceSends[s.space] = s
	return m.dispatchSpaceSends(s.ops)
}

// buildSpaceSends fixes every machine's send of the draft, or says why
// none can go: a draft that doesn't resolve, or one send that wouldn't
// pass, refuses them all.
func (m *Model) buildSpaceSends(draft string) (*spaceSendState, string) {
	a := m.resolveSpaceDraft(draft)
	if a.problem != "" {
		return nil, a.problem
	}
	s := &spaceSendState{space: m.conv.selected.spaceID, draft: draft}
	for i, t := range a.targets {
		op, err := m.spaceOpFor(a, t, i == 0)
		if err != nil {
			return nil, safe(t.machine.label) + ": " + err.Error() + "; nothing was sent"
		}
		s.ops = append(s.ops, op)
	}
	return s, ""
}

// spaceSendProblem is why nothing can be sent from the tab now, or "".
func (m *Model) spaceSendProblem() string {
	switch {
	case m.compose.draftEmpty():
		return "type @ to pick who gets it"
	case !m.contactsAvailable():
		return "this broker doesn't carry messages to other machines; upgrade it"
	case !m.ready():
		return "not connected; the draft is kept"
	case m.spaceSendsUnsettled(m.conv.selected.spaceID):
		return "the last message from this space tab is still being sent"
	}
	return ""
}

func (m *Model) spaceSendsUnsettled(space string) bool {
	s := m.spaceSends[space]
	return s != nil && s.count(spaceSendPending) > 0
}

// spaceOpFor fixes one machine's send, checked as the broker will check
// it; the first carries ours.
func (m *Model) spaceOpFor(a spaceAddress, t *spaceTarget, first bool) (*spaceOp, error) {
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpSend, ContactKey: t.machine.key,
		MessageID: uuid.NewString(), ContactText: a.text, ContactTo: t.to}
	if first {
		msg.ContactHere, msg.ContactOperatorHere = a.here, a.operatorHere
	}
	if err := protocol.ValidateContactRequest(msg); err != nil {
		return nil, err
	}
	if m.opts.Seal != nil {
		msg.Seal = m.opts.Seal(msg) // signed once, so a retry repeats it exactly (#115)
	}
	return &spaceOp{contactOp: contactOp{msg: msg}, label: t.machine.label, state: spaceSendPending}, nil
}

func (m *Model) dispatchSpaceSends(ops []*spaceOp) tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(ops))
	for _, op := range ops {
		cmds = append(cmds, m.dispatchSpaceOp(op))
	}
	m.status = "sending to " + plural(len(ops), "machine") + "…"
	return tea.Batch(cmds...)
}

func (m *Model) dispatchSpaceOp(op *spaceOp) tea.Cmd {
	op.state, op.reason, op.unknown = spaceSendPending, "", false
	return m.request(kindSpaceSend, op.msg, op.msg.ContactKey, op.msg.MessageID)
}

// retrySpaceSends sends the refused ones again, exactly as first built,
// to the machines the current roster still lets this one message.
func (m *Model) retrySpaceSends(s *spaceSendState) tea.Cmd {
	machines, problem := m.currentSpaceMachines()
	if problem != "" {
		m.status = problem
		return nil
	}
	var again []*spaceOp
	for _, op := range s.ops {
		if op.state != spaceSendRefused {
			continue
		}
		if why := m.stillSendable(machines, op); why != "" {
			op.reason = why
			continue
		}
		again = append(again, op)
	}
	if len(again) == 0 {
		m.settleSpaceSend(s)
		return nil
	}
	return m.dispatchSpaceSends(again)
}

// stillSendable is why op can't go now, or "": its machine must still be
// in the space and messageable, each agent it is to still listed there,
// and each of ours it tags still here.
func (m *Model) stillSendable(machines []spaceMachine, op *spaceOp) string {
	key := op.msg.ContactKey
	i := slices.IndexFunc(machines, func(mc spaceMachine) bool { return mc.key == key })
	switch {
	case i < 0:
		return "no longer in this space"
	case !m.canSend(key):
		return cmp0(m.machineReach(key), "not reachable from here")
	}
	if gone := missingAgents(machines[i].agents, op.msg.ContactTo); gone != "" {
		return gone + " no longer listed there"
	}
	if blocked := machines[i].blockedAgent(op.msg.ContactTo); blocked != "" {
		return blocked
	}
	if gone := m.missingHere(op.msg.ContactHere); gone != "" {
		return gone + " no longer here"
	}
	return ""
}

// missingAgents are the agents of want not in listed, joined, or "".
func missingAgents(listed, want []string) string {
	var gone []string
	for _, a := range want {
		if !slices.Contains(listed, a) {
			gone = append(gone, a)
		}
	}
	return strings.Join(gone, ", ")
}

// missingHere are the agents of ours a send tags that this side no
// longer knows, joined, or "".
func (m *Model) missingHere(here []string) string {
	known := make([]string, 0, len(m.agents.list))
	for _, a := range m.agents.list {
		known = append(known, a.AgentID)
	}
	return missingAgents(known, here)
}

func cmp0(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// spaceSendResult settles one machine's send, and the draft once all are.
func (m *Model) spaceSendResult(req pendingRequest, resp protocol.Message) tea.Cmd {
	s, op := m.pendingSpaceOp(req)
	if op == nil {
		return nil // an answer to a send already settled
	}
	m.recordSpaceResult(op, resp)
	if s.count(spaceSendPending) == 0 {
		m.settleSpaceSend(s)
	}
	return nil
}

// pendingSpaceOp is the unsettled send an answer is for, and its space's
// sends; nil when there is none.
func (m *Model) pendingSpaceOp(req pendingRequest) (*spaceSendState, *spaceOp) {
	if len(req.ids) < 2 {
		return nil, nil
	}
	for _, s := range m.spaceSends {
		if op := s.find(req.ids[1]); op != nil && op.state == spaceSendPending {
			return s, op
		}
	}
	return nil, nil
}

// recordSpaceResult settles op: refused with the broker's reason, or
// accepted, its message shown in the machine's conversation.
func (m *Model) recordSpaceResult(op *spaceOp, resp protocol.Message) {
	if resp.Type != protocol.TypeOperatorContactResult || resp.ContactMessage == nil {
		op.state, op.reason = spaceSendRefused, refusalReason(resp)
		return
	}
	op.state = spaceSendAccepted
	m.contacts.thread(op.msg.ContactKey).merge([]protocol.ContactMessageView{*resp.ContactMessage})
}

// settleSpaceSend reports the outcome: the draft clears when every
// machine took it; otherwise it stays, and Enter tries the refused again.
func (m *Model) settleSpaceSend(s *spaceSendState) {
	o := s.outcomes()
	if len(o.refused)+len(o.unknown) == 0 {
		m.clearSentDraft(s)
		delete(m.spaceSends, s.space)
		m.status = "queued for " + strings.Join(o.sent, ", ") + "; it leaves at each one's next sync"
		return
	}
	m.status = o.summary()
}

// spaceOutcomes are a draft's sends by how they ended.
type spaceOutcomes struct{ sent, refused, unknown []string }

func (s *spaceSendState) outcomes() spaceOutcomes {
	var o spaceOutcomes
	for _, op := range s.ops {
		switch op.state {
		case spaceSendAccepted:
			o.sent = append(o.sent, safe(op.label))
		case spaceSendUnknown:
			o.unknown = append(o.unknown, safe(op.label)+" ("+op.reason+")")
		default:
			o.refused = append(o.refused, safe(op.label)+": "+op.reason)
		}
	}
	return o
}

// summary says who got it, who refused it and why, and where it may have
// arrived without this side knowing.
func (o spaceOutcomes) summary() string {
	var parts []string
	if len(o.sent) > 0 {
		parts = append(parts, "sent to "+strings.Join(o.sent, ", "))
	}
	if len(o.refused) > 0 {
		parts = append(parts, "not sent to "+strings.Join(o.refused, "; ")+" · Enter tries again")
	}
	if len(o.unknown) > 0 {
		parts = append(parts, "may have arrived, not sent again: "+strings.Join(o.unknown, "; "))
	}
	return strings.Join(parts, "; ")
}

// clearSentDraft clears the draft the sends came from, open or saved in
// its tab, if it is still unchanged.
func (m *Model) clearSentDraft(s *spaceSendState) {
	if m.conv.selected.spaceID == s.space {
		if m.compose.editor.Value() == s.draft {
			m.compose.resetDraft()
		}
		return
	}
	if v := m.conv.saved[spaceKey(s.space)]; v != nil && v.compose.editor.Value() == s.draft {
		v.compose.resetDraft()
	}
}

// spaceSendsDisconnected leaves the sends in flight unknown: their answers
// may be lost.
func (m *Model) spaceSendsDisconnected() {
	for _, s := range m.spaceSends {
		for _, op := range s.ops {
			if op.state == spaceSendPending {
				op.unknown = true
			}
		}
	}
}

// resendLostSpaceSends, once the open space's roster and this side's
// pairing listing are current again, resends unchanged its sends whose
// answers were lost, or leaves them unknown where they may no longer go.
// It says so only when that changed something.
func (m *Model) resendLostSpaceSends() tea.Cmd {
	s := m.lostSendsToResend()
	if s == nil {
		return nil
	}
	machines, problem := m.spaceMachines()
	if problem != "" {
		return nil // not until the roster is read again
	}
	var cmds []tea.Cmd
	for _, op := range s.ops {
		cmds = append(cmds, m.resendLost(machines, op))
	}
	if s.count(spaceSendPending) == 0 {
		m.settleSpaceSend(s)
	}
	return tea.Batch(cmds...)
}

// lostSendsToResend is the open space's sends with an answer lost, once
// the reads they wait for are current; nil otherwise.
func (m *Model) lostSendsToResend() *spaceSendState {
	s := m.spaceSends[m.conv.selected.spaceID]
	if s == nil || !s.hasLost() {
		return nil
	}
	if !m.spaceReadsCurrent() {
		return nil
	}
	return s
}

// hasLost: a send's answer was lost and it hasn't gone again.
func (s *spaceSendState) hasLost() bool {
	return slices.ContainsFunc(s.ops, func(op *spaceOp) bool { return op.state == spaceSendPending && op.unknown })
}

// spaceReadsCurrent: no read of the pairing listing or of the open
// space's roster is under way, so both are the newest this connection has.
func (m *Model) spaceReadsCurrent() bool {
	if !m.ready() || m.requested(kindPairingQuiet, protocol.PairingOpList) {
		return false
	}
	return !m.requested(kindSpaceRoster, m.conv.selected.spaceID)
}

// refreshing is what a space tab says while its reads are under way.
const refreshing = "checking who can be reached…"

func (m *Model) resendLost(machines []spaceMachine, op *spaceOp) tea.Cmd {
	if op.state != spaceSendPending || !op.unknown {
		return nil
	}
	if why := m.stillSendable(machines, op); why != "" {
		op.state, op.unknown, op.reason = spaceSendUnknown, false, why
		return nil
	}
	return m.dispatchSpaceOp(op)
}
