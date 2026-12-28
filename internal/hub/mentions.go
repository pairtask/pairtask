package hub

import (
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// Mentions (#164) mark the members of a room or group an operator message
// addresses. They are attention, not routing: the audience stays the room or
// the group. The shape is checked before the retry lookup, and a tag's
// membership, connection and version after it (#278, checkAssigned), so a
// retry of an accepted message still gets its outcome after members leave or
// the room goes.

// canonicalMentions sorts and deduplicates the mentions, and refuses them
// outside a room or group, beyond the cap, or outside a group's members.
func canonicalMentions(msg *protocol.Message, scope store.OperatorScope) *routingError {
	ids := canonicalTags(msg.Mentions)
	if ids == nil {
		msg.Mentions = nil
		return nil
	}
	if !mentionScope(*msg, scope) {
		return &routingError{protocol.ErrMalformedFrame, "mentions need everyone, a room or a group"}
	}
	if len(ids) > protocol.MaxMentions {
		return &routingError{protocol.ErrInvalidMention, "at most 16 mentions"}
	}
	for _, id := range ids {
		if rerr := mentionInScope(id, scope); rerr != nil {
			return rerr
		}
	}
	msg.Mentions = ids
	return nil
}

// canonicalTags is tags sorted, each once, or nil for none, so the same tags
// in another order are the same message.
func canonicalTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	ids := slices.Clone(tags)
	slices.Sort(ids)
	return slices.Compact(ids)
}

// mentionScope: tags go on a message to everyone or a room, where they
// assign (#278), or to a group, where they mark attention.
func mentionScope(_ protocol.Message, scope store.OperatorScope) bool {
	if scope.Kind == store.ScopeAll {
		return true
	}
	return scope.Kind == store.ScopeGroup && len(scope.Members) > 1
}

func mentionInScope(id string, scope store.OperatorScope) *routingError {
	if err := protocol.ValidateAgentID(taggedAgent(id)); err != nil {
		return &routingError{protocol.ErrMalformedFrame, err.Error()}
	}
	if scope.Kind == store.ScopeGroup && !slices.Contains(scope.Members, id) {
		return &routingError{protocol.ErrInvalidMention, id + " is not in the group"}
	}
	return nil
}

// taggedAgent is the agent ID a tag names: a paired machine's agent as
// AGENT@KEY is checked apart from the machine's whole key, so an ID of
// full length can be tagged there too (#659); any other tag is itself.
func taggedAgent(tag string) string {
	i := strings.LastIndex(tag, "@")
	if i <= 0 || peer.ValidIdentityKey(tag[i+1:]) != nil {
		return tag
	}
	return tag[:i]
}
