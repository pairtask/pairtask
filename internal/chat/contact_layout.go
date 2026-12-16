package chat

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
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

// messageHead is "HH:MM  FROM → TO", marked [remote] when received, wrapped
// rather than cut when the tab is narrow.
func (m *Model) messageHead(s contactSides, v protocol.ContactMessageView) []renderLine {
	head := mutedStyle.Render(v.CreatedAt.Local().Format("15:04")+"  ") +
		s.senderStyled(v) + " → " + s.recipients(v)
	if v.Direction == "in" {
		head += mutedStyle.Render(" [remote]") + ackMark(v)
	}
	head += roomNote(v)
	width := m.transcriptWidth() - gutterWidth // the gutter goes before it (#673)
	if ansi.StringWidth(head) <= width {
		return []renderLine{{text: head}}
	}
	return wrappedRows(head, wrap(head, width), flush)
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

// replyRows is "↳ re HH:MM FROM" for a reply whose parent is loaded, else
// "↳ re an earlier message"; nothing for a message that answers none.
func (m *Model) replyRows(s contactSides, v protocol.ContactMessageView, thread map[rowRef]protocol.ContactMessageView) []renderLine {
	if v.ReplyID == "" {
		return nil
	}
	text := "↳ re an earlier message"
	if p, ok := replyParent(v, thread); ok {
		text = "↳ re " + p.CreatedAt.Local().Format("15:04") + " " + s.sender(p)
	}
	return m.mutedRows([]string{text})
}

// messageStatusRows are the review, the hold there (#293), the outbound
// state, each acknowledgment and the review's IDs on either side: one muted
// line each, in that order.
func (m *Model) messageStatusRows(s contactSides, v protocol.ContactMessageView, withState bool) []renderLine {
	var rows []string
	if review := strings.TrimPrefix(reviewHead(s.ws, v, m.look(m.reviewSig.dotOff)), " · "); review != "" {
		rows = append(rows, review)
	}
	if consent := consentSummary(v.Consent, v.ConsentReason); consent != "" {
		rows = append(rows, consent)
	}
	if v.Direction == "out" && withState {
		rows = append(rows, m.outboundState(v))
	}
	if signed := m.signedRow(v); signed != "" {
		rows = append(rows, signed)
	}
	for _, a := range v.AgentAcks {
		rows = append(rows, "· "+theirAgents([]string{a}, s.ws)+": acknowledged")
	}
	rows = append(rows, contactClaimRows(s, v)...)
	rows = append(rows, fileRefRows(v.Files)...)
	return m.mutedRows(append(rows, reviewIDRows(v)...))
}

func contactClaimRows(s contactSides, v protocol.ContactMessageView) []string {
	if v.MessageClaims == nil {
		return nil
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

// mutedRows indents texts as a body, each wrapped at the tab's width.
func (m *Model) mutedRows(texts []string) []renderLine {
	var out []renderLine
	for _, text := range texts {
		out = append(out, m.contactDetailRows(text, mutedStyle)...)
	}
	return out
}
