package chat

import (
	"cmp"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/pairtask/pairtask/internal/protocol"
)

// A paired workspace's messages read like local ones (#275): the time and
// who wrote to whom, the message a reply answers, the body, then one muted
// line each for the review, the outbound state and every acknowledgment.
// No message number shows: a contact's sequences are per direction and
// would read as local ones.

// contactSides names a message's two ends as this side shows them: ours as
// "you" or a bare agent ID, theirs as "⇄ WORKSPACE" or AGENT@WORKSPACE, so
// their agents never read as ours.
type contactSides struct {
	c  protocol.PairingContactView
	ws workspaceLabel
}

func sidesOf(c protocol.PairingContactView) contactSides {
	return contactSides{c: c, ws: workspaceTag(c)}
}

func (s contactSides) ours(agents []string) string {
	return agentNames(agents, "you")
}

func (s contactSides) theirs(agents []string) string {
	if len(agents) == 0 {
		return "⇄ " + safe(machineLabelOf(s.c))
	}
	return theirAgents(agents, s.ws)
}

// sender is who wrote v, recipients whom it is to: received, the sender is
// theirs and the recipients ours; sent, the reverse.
func (s contactSides) sender(v protocol.ContactMessageView) string {
	var from []string
	if v.From != "" {
		from = []string{v.From}
	}
	if v.Direction == "in" {
		return s.theirs(from)
	}
	return s.ours(from)
}

func (s contactSides) recipients(v protocol.ContactMessageView) string {
	if v.Direction == "in" {
		if v.ToOperator {
			return "you, " + s.ours(v.To) // to this side's operator and agents together (#663)
		}
		return s.ours(v.To)
	}
	if v.ToOperator {
		return "everyone on " + safe(machineLabelOf(s.c)) + " (their operator, " + s.theirs(v.To) + ")" + storedHome(v)
	}
	return s.theirs(v.To) + storedHome(v)
}

// messageHead is the message's one header row (§5), as every
// conversation draws it: the sender and their machine, the recipient when
// it isn't everyone here, the time.
func (m *Model) messageHead(s contactSides, v protocol.ContactMessageView) []renderLine {
	return []renderLine{{text: m.contactHead(s, v).render(m.contactWidth(), m.numbersShown())}}
}

// contactHead is what v's header says in its machine's tab.
func (m *Model) contactHead(s contactSides, v protocol.ContactMessageView) msgHead {
	h := msgHead{at: v.CreatedAt, seq: uint64(v.Cursor)}
	if v.Direction == "in" {
		h.sender = cmp.Or(v.From, "their person")
		h.person, h.slot = v.From == "", m.idSlot(contactSenderID(s.c.IdentityKey, v))
		h.machine = m.contactLabelOf(contactKey(s.c.IdentityKey)) // its name; the key only when two share it
		h.to = agentNames(v.To, "") + roomNote(v)
		return h
	}
	if v.From == "" {
		h.sender, h.you = "you", true
	} else {
		h.sender, h.slot = v.From, m.idSlot(contactSenderID(s.c.IdentityKey, v))
	}
	if !v.ToOperator {
		h.to = theirNames(m.contactLabelOf(contactKey(s.c.IdentityKey)), v.To)
	}
	h.to += storedHome(v) + roomNote(v)
	return h
}

// theirNames is who on their machine a message went to: its agents by
// name with the machine after them, muted, so an agent of theirs never
// reads as one here with the same name; or the machine itself for its
// person.
func theirNames(label string, agents []string) string {
	machine := safe(label)
	if len(agents) == 0 {
		return machine
	}
	return agentNames(agents, "") + mutedStyle.Render(" · "+machine)
}

// contactGroup is what decides whether v shares the header of the message
// before it (§5).
func (m *Model) contactGroup(c protocol.PairingContactView, v protocol.ContactMessageView) msgGroup {
	h := m.contactHead(sidesOf(c), v)
	// What it reads as, and the raw recipients under it: two sends that read
	// alike but went to different agents, or to the operator too, don't share.
	to := h.to + "\x00" + strings.Join(v.To, ",")
	if v.ToOperator {
		to += "\x00operator"
	}
	g := msgGroup{sender: v.Direction + "/" + h.sender, machine: c.IdentityKey, to: to, at: h.at, reply: v.ReplyID != ""}
	if v.Direction == "in" {
		g.ack = v.AckState
	}
	return g
}

// senderStyled colors the sender as local chat does: this side's operator
// as you, any agent or their operator in its own color.
func (s contactSides) senderStyled(v protocol.ContactMessageView) string {
	name := s.sender(v)
	switch {
	case v.Direction == "in":
		return agentStyle(s.c.IdentityKey).Render(name)
	case v.From == "":
		return youStyle.Render(name)
	}
	return agentStyle(v.From).Render(name)
}

// replyParent is the message v answers in this contact's loaded thread:
// the same wire ID can be one sent and one received, so the side the reply
// names decides which, and a side it doesn't name decides nothing; it is
// one of v's own pairing, never another's that reused the ID (#276).
func replyParent(v protocol.ContactMessageView, thread map[rowRef]protocol.ContactMessageView) (protocol.ContactMessageView, bool) {
	direction, ok := parentDirection(v)
	if !ok {
		return protocol.ContactMessageView{}, false
	}
	want := rowRef{direction, v.PairingEpoch, v.ReplyID}
	p, found := thread[want]
	return p, found
}

// parentDirection: a parent by the reply's sender was written on the same
// side as the reply, one by its receiver on the other.
func parentDirection(v protocol.ContactMessageView) (string, bool) {
	switch v.ReplySide {
	case protocol.ReplyBySender:
		return v.Direction, true
	case protocol.ReplyByReceiver:
		if v.Direction == "in" {
			return "out", true
		}
		return "in", true
	}
	return "", false
}

// replyRows is "↳ who: first line" for a reply whose parent is loaded,
// else "↳ an earlier message" (§5); nothing for a message that answers none.
func (m *Model) replyRows(s contactSides, v protocol.ContactMessageView, thread map[rowRef]protocol.ContactMessageView) []renderLine {
	if v.ReplyID == "" {
		return nil
	}
	width := m.contactWidth() - len(body) - bodyInset
	p, ok := replyParent(v, thread)
	if !ok {
		return []renderLine{{text: string(body) + replyRow("", "", false, width)}}
	}
	who := m.contactHead(s, p).sender
	return []renderLine{{text: string(body) + replyRow(who, p.Text, true, width)}}
}

// messageStatusRows are the review, the hold there (#293), the outbound
// state, each acknowledgment and the review's IDs on either side: one muted
// line each, in that order.
func (m *Model) messageStatusRows(s contactSides, v protocol.ContactMessageView, withState bool) []renderLine {
	out := m.mutedRows(nonEmpty(strings.TrimPrefix(reviewHead(s.ws, v, m.look(m.reviewSig.dotOff)), " · "),
		consentSummary(v.Consent, v.ConsentReason)))
	if withState {
		out = append(out, m.stateRows(v)...)
	}
	rows := nonEmpty(expiredNote(v), m.signedRow(v))
	rows = append(rows, m.contactClaimRows(s, v)...)
	rows = append(rows, fileRefRows(v.Files)...)
	return append(out, m.mutedRows(append(rows, reviewIDRows(v)...))...)
}

// stateRows are a sent message's state in the words of §6, styled already:
// muted, a failure red; none for a received one.
func (m *Model) stateRows(v protocol.ContactMessageView) []renderLine {
	if v.Direction != "out" {
		return nil
	}
	if state := m.outboundState(v); state != "" {
		return m.detailRowsAt(state, lipgloss.NewStyle(), m.underWidth())
	}
	return nil
}

// expiredNote says a received message expired before its acknowledgment.
func expiredNote(v protocol.ContactMessageView) string {
	if v.Direction == "in" && v.AckState == protocol.AckExpired {
		return "expired before you acknowledged it"
	}
	return ""
}

// nonEmpty is the given rows without the empty ones.
func nonEmpty(rows ...string) []string {
	var out []string
	for _, r := range rows {
		if r != "" {
			out = append(out, r)
		}
	}
	return out
}

func (m *Model) contactClaimRows(s contactSides, v protocol.ContactMessageView) []string {
	if v.MessageClaims == nil {
		return nil
	}
	if v.Room != "" {
		s.ws = workspaceLabel(m.machineOf(protocol.Message{ContactKey: s.c.IdentityKey})) // never reads as "here" or another machine
		return nonEmpty(roomClaimWords(s, v))
	}
	var rows []string
	for _, claim := range v.Claims {
		name := safe(claim.AgentID)
		if claim.Remote != nil {
			name = theirAgents([]string{claim.AgentID}, s.ws)
		}
		line := "◇ " + safe(claim.Task) + ": " + name + " (" + safe(claim.Role) + ", " + safe(claim.State) + ")"
		if claim.Remote != nil {
			line += " · last reported " + claim.ClaimedAt.UTC().Format("2006-01-02 15:04Z")
		}
		rows = append(rows, line)
	}
	if v.Truncated {
		rows = append(rows, "claims truncated: more recorded")
	}
	return rows
}

// mutedRows indents texts as a body, each wrapped at what a message's
// lines under its header have.
func (m *Model) mutedRows(texts []string) []renderLine {
	var out []renderLine
	for _, text := range texts {
		out = append(out, m.detailRowsAt(text, mutedStyle, m.underWidth())...)
	}
	return out
}

// underWidth is the text width of a ⇄ message's line under its header:
// the pane less the gutter, the body's indent and bodyInset.
func (m *Model) underWidth() int { return m.contactWidth() - len(body) - bodyInset + gutterWidth }
