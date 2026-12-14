package chat

import (
	"github.com/pairtask/pairtask/internal/protocol"
)

// A pairing made again (#638): by hand, or by a team space ending its
// connection and making it anew. The new pairing starts with nothing
// shared, on both sides. The chat says when that happened and which
// agents this side shared before and doesn't now. It never shares
// anything itself, and doesn't suggest that it should be shared again.

// pairedSince is when the pairing was made: the first time, and for one
// made again, when that was.
func pairedSince(c protocol.PairingContactView) string {
	if c.MadeAt == nil {
		return "paired " + when(c.EstablishedAt)
	}
	return "first paired " + when(c.EstablishedAt) + " · made again " + when(*c.MadeAt)
}

// remadeNote states what a remade pairing no longer shares: the agents
// this side shared under the pairing before it and doesn't share now. It
// is a record of what was, not advice: whether to share any of them
// again is the operator's to decide, with the ordinary command. "" for a
// first pairing, and once none of them is unshared.
func remadeNote(c protocol.PairingContactView) string {
	if len(c.SharedBefore) == 0 {
		return ""
	}
	made := "this connection was made again"
	if c.MadeAt != nil {
		made += " " + when(*c.MadeAt)
	}
	return made + " · shared before it, not shared now: " + agentNames(c.SharedBefore, "") +
		" · /pair share AGENT in its ⇄ tab shares one, if you still want to"
}

// remadeRows is the note as a row of /pair status, or none.
func remadeRows(c protocol.PairingContactView) []string {
	note := remadeNote(c)
	if note == "" {
		return nil
	}
	return []string{warnStyle.Render("      " + note)}
}

// remadeCardRows is the note on the contact's card, or none.
func (m *Model) remadeCardRows(c protocol.PairingContactView) []renderLine {
	note := remadeNote(c)
	if note == "" {
		return nil
	}
	return m.contactDetailRows(note, warnStyle)
}

