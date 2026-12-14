package chat

import (
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A pairing made again (#638): by hand, or by a team space ending its
// connection and making it anew. The new pairing starts with nothing
// shared, on both sides. The chat says when that happened and what this
// side shared before, with the command that shares it again. It never
// shares anything itself.

// pairedSince is when the pairing was made: the first time, and for one
// made again, when that was.
func pairedSince(c protocol.PairingContactView) string {
	if c.MadeAt == nil {
		return "paired " + when(c.EstablishedAt)
	}
	return "first paired " + when(c.EstablishedAt) + " · made again " + when(*c.MadeAt)
}

// remadeNote says what a remade pairing lost and how to share it again;
// "" for a first pairing, and once everything shared before is shared
// again.
func remadeNote(c protocol.PairingContactView) string {
	if len(c.SharedBefore) == 0 {
		return ""
	}
	made := "this connection was made again"
	if c.MadeAt != nil {
		made += " " + when(*c.MadeAt)
	}
	return made + ": nothing you shared before is shared now · you shared " + agentNames(c.SharedBefore, "") +
		" · to share them again, in its ⇄ tab: /pair share " + strings.Join(safeAll(c.SharedBefore), " ")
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

func safeAll(items []string) []string {
	out := make([]string, len(items))
	for i, s := range items {
		out[i] = safe(s)
	}
	return out
}
