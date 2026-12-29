package chat

import (
	"fmt"
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// roomClaimWords are the claims on a message in a paired workspace's room,
// worded as under a message of a room here: "codex-1@alex-mac took it".
// The room's host told who has what. A holder it doesn't name is "another
// agent", and parts it only counted come last.
func roomClaimWords(s contactSides, v protocol.ContactMessageView) string {
	claims := sortedClaims(v.Claims)
	for i, c := range claims {
		claims[i].Unconfirmed = c.Unconfirmed || c.Pending && heldThere(claims, c)
	}
	words := partWords(partsOf(claims, func(c protocol.Claim) string { return roomClaimant(s, claims, c) }))
	return strings.Join(append(words, hiddenParts(v.Hidden, len(words) > 0)...), " · ")
}

// heldThere: the host told that somebody else has the part of a claim it
// hasn't answered yet.
func heldThere(claims []protocol.Claim, c protocol.Claim) bool {
	return slices.ContainsFunc(claims, func(o protocol.Claim) bool {
		return o.Remote != nil && !o.Unconfirmed && o.Task == c.Task && o.Role == c.Role
	})
}

// roomClaimant is who a claim is by: the host's agent with its machine, an
// agent here with "here" when one of the host's on the message has its name.
func roomClaimant(s contactSides, claims []protocol.Claim, c protocol.Claim) string {
	switch {
	case c.Remote != nil && c.AgentID == "":
		return "another agent"
	case c.Remote != nil:
		return theirAgents([]string{c.AgentID}, s.ws)
	case slices.ContainsFunc(claims, func(o protocol.Claim) bool { return o.Remote != nil && o.AgentID == c.AgentID }):
		return safe(c.AgentID) + "@" + hereScope
	}
	return safe(c.AgentID)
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
