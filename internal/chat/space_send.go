package chat

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Sending from a space tab: one contact send per tagged machine, each
// fixed when the draft is sent (its ID, text, recipients and seal) and
// never rebuilt. Ours that the draft tags ride on the first send only, so
// they get one copy. A send whose answer was lost is resent unchanged
// after a reconnect; one the broker refused is tried again, unchanged,
// only when the operator presses Enter on the same draft. The draft clears
// once every send was accepted.

const kindSpaceSend = "space send"

func init() { responseHandlers[kindSpaceSend] = (*Model).spaceSendResult }

// Space send states.
const (
	spaceSendPending  = "pending"
	spaceSendAccepted = "accepted"
	spaceSendRefused  = "refused"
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
	if m.sameSpaceDraft(draft) {
		return m.retrySpaceSends(m.spaceSend)
	}
	a := m.resolveSpaceDraft(draft)
	if a.problem != "" {
		m.status = a.problem
		return nil
	}
	s := &spaceSendState{space: m.conv.selected.spaceID, draft: draft}
	for i, t := range a.targets {
		s.ops = append(s.ops, m.spaceOpFor(a, t, i == 0))
	}
	m.spaceSend = s
	return m.dispatchSpaceSends(s.ops)
}

// sameSpaceDraft: the last space sends came from this tab's draft as it
// is now, so Enter tries their refused ones again.
func (m *Model) sameSpaceDraft(draft string) bool {
	s := m.spaceSend
	if s == nil || s.space != m.conv.selected.spaceID {
		return false
	}
	return s.draft == draft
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
	case m.spaceSend != nil && m.spaceSend.count(spaceSendPending) > 0:
		return "the last message from a space tab is still being sent"
	}
	return ""
}

// spaceOpFor fixes one machine's send; the first carries ours.
func (m *Model) spaceOpFor(a spaceAddress, t *spaceTarget, first bool) *spaceOp {
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpSend, ContactKey: t.machine.key,
		MessageID: uuid.NewString(), ContactText: a.text, ContactTo: t.to}
	if first {
		msg.ContactHere, msg.ContactOperatorHere = a.here, a.operatorHere
	}
	if m.opts.Seal != nil {
		msg.Seal = m.opts.Seal(msg) // signed once, so a retry repeats it exactly (#115)
	}
	return &spaceOp{contactOp: contactOp{msg: msg}, label: t.machine.label, state: spaceSendPending}
}

func (m *Model) dispatchSpaceSends(ops []*spaceOp) tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(ops))
	for _, op := range ops {
		op.state, op.reason, op.unknown = spaceSendPending, "", false
		cmds = append(cmds, m.request(kindSpaceSend, op.msg, op.msg.ContactKey, op.msg.MessageID))
	}
	m.status = "sending to " + plural(len(ops), "machine") + "…"
	return tea.Batch(cmds...)
}

// retrySpaceSends sends the refused ones again, exactly as first built.
func (m *Model) retrySpaceSends(s *spaceSendState) tea.Cmd {
	var again []*spaceOp
	for _, op := range s.ops {
		if op.state == spaceSendRefused {
			again = append(again, op)
		}
	}
	if len(again) == 0 {
		return nil
	}
	return m.dispatchSpaceSends(again)
}

// spaceSendResult settles one machine's send, and the draft once all are.
func (m *Model) spaceSendResult(req pendingRequest, resp protocol.Message) tea.Cmd {
	op := m.pendingSpaceOp(req)
	if op == nil {
		return nil // an answer to a send already settled
	}
	m.recordSpaceResult(op, resp)
	if m.spaceSend.count(spaceSendPending) == 0 {
		m.settleSpaceSend(m.spaceSend)
	}
	return nil
}

// pendingSpaceOp is the unsettled send an answer is for, or nil.
func (m *Model) pendingSpaceOp(req pendingRequest) *spaceOp {
	if m.spaceSend == nil || len(req.ids) < 2 {
		return nil
	}
	if op := m.spaceSend.find(req.ids[1]); op != nil && op.state == spaceSendPending {
		return op
	}
	return nil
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
	sent, refused := s.outcomes()
	if len(refused) == 0 {
		m.clearSentDraft(s)
		m.spaceSend = nil
		m.status = "queued for " + strings.Join(sent, ", ") + "; it leaves at each one's next sync"
		return
	}
	m.status = "not sent to " + strings.Join(refused, "; ") + " · Enter tries again"
	if len(sent) > 0 {
		m.status = "sent to " + strings.Join(sent, ", ") + "; " + m.status
	}
}

// outcomes are the machines that took the message, and those that
// refused it with why.
func (s *spaceSendState) outcomes() (sent, refused []string) {
	for _, op := range s.ops {
		if op.state == spaceSendAccepted {
			sent = append(sent, safe(op.label))
		} else {
			refused = append(refused, safe(op.label)+": "+op.reason)
		}
	}
	return sent, refused
}

// clearSentDraft clears the draft the sends came from, if it is still
// open and unchanged.
func (m *Model) clearSentDraft(s *spaceSendState) {
	if m.conv.selected.spaceID != s.space {
		return
	}
	if m.compose.editor.Value() == s.draft {
		m.compose.resetDraft()
	}
}

// spaceSendsDisconnected leaves the sends in flight unknown: their answers
// may be lost, so they are resent unchanged after the reconnect.
func (m *Model) spaceSendsDisconnected() {
	if s := m.spaceSend; s != nil {
		for _, op := range s.ops {
			if op.state == spaceSendPending {
				op.unknown = true
			}
		}
	}
}

// resendSpaceSends resends the sends whose answers were lost, unchanged.
func (m *Model) resendSpaceSends() tea.Cmd {
	s := m.spaceSend
	if s == nil {
		return nil
	}
	var cmds []tea.Cmd
	for _, op := range s.ops {
		if op.state == spaceSendPending && op.unknown {
			op.unknown = false
			cmds = append(cmds, m.request(kindSpaceSend, op.msg, op.msg.ContactKey, op.msg.MessageID))
		}
	}
	return tea.Batch(cmds...)
}
