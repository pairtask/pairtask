package chat

import (
	"fmt"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// roomClaimWords are the claims on a message in a paired workspace's room,
// worded as under a message of a room here: "codex-1@alex-mac took it".
// The room's host told who has what. A holder it doesn't name is "another
// agent", and parts it only counted come last. A claim it hasn't answered
// is not confirmed, and never reads as won.
func roomClaimWords(s contactSides, v protocol.ContactMessageView) string {
	var answered, open []protocol.Claim
	for _, c := range sortedClaims(v.Claims) {
		if c.Pending {
			open = append(open, c)
		} else {
			answered = append(answered, c)
		}
	}
	by := func(c protocol.Claim) string { return roomClaimant(s, c) }
	words := partWords(partsOf(answered, by))
	for _, p := range partsOf(open, by) {
		words = append(words, openWords(p, s.ws))
	}
	return strings.Join(append(words, hiddenParts(v.Hidden, len(words) > 0)...), " · ")
}

// openWords is a claim the host hasn't answered: "claude-1@here: answer
// (not confirmed by alex-mac)". A finished one says so as well: somebody
// this side hasn't heard of may still have the part.
func openWords(p claimedPart, host workspaceLabel) string {
	open := "not" + keptSpace + "confirmed by" + keptSpace + keptName(string(host)) + ")"
	words := p.words([]claimedPart{p})
	if p.State == protocol.ClaimDone {
		return strings.TrimSuffix(words, ")") + ", " + open
	}
	return words + " (" + open
}

// roomClaimant is who a claim is by, always with the machine: this side
// can't tell who else in the host's room has the name.
func roomClaimant(s contactSides, c protocol.Claim) string {
	switch {
	case c.Remote == nil:
		return safe(c.AgentID) + "@" + hereScope
	case c.AgentID == "":
		return "another agent"
	}
	return theirAgents([]string{c.AgentID}, s.ws)
}

// hiddenParts says how many parts agents have that the host doesn't name.
func hiddenParts(n int, more bool) []string {
	if n == 0 {
		return nil
	}
	word := "part"
	if n > 1 {
		word += "s"
	}
	if more {
		word = "more " + word
	}
	return []string{fmt.Sprintf("%d %s taken", n, word)}
}
