package hub

import (
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// An agent's tags in a room (v38): who it wants to look at its post. They
// ask for attention and nothing more, so nothing here reaches the paths an
// operator's tags take to assign a reply (assignments.go), and the post's
// audience stays as it was frozen.

// checkAgentMentions admits tags on a post to everyone or a room from v38;
// roomTags then wants a room, which a reply may take from its parent.
func checkAgentMentions(msg protocol.Message, version int) *routingError {
	switch {
	case len(msg.Mentions) == 0:
		return nil
	case version < protocol.AgentMentionsVersion:
		return &routingError{protocol.ErrMalformedFrame, "mentions are operator-only"}
	case msg.To != protocol.Broadcast || msg.Workspace != "":
		return errTagsNeedRoom
	case len(canonicalTags(msg.Mentions)) > protocol.MaxMentions:
		return &routingError{protocol.ErrInvalidMention, "at most 16 mentions"}
	}
	return checkTagIDs(msg.Mentions)
}

// errTagsNeedRoom: an agent tags members of a room of this workspace.
var errTagsNeedRoom = &routingError{protocol.ErrInvalidMention, "mentions go with a post to a room of this workspace: set to to \"*\" and room"}

func checkTagIDs(tags []string) *routingError {
	for _, id := range tags {
		if id == protocol.OperatorID {
			continue
		}
		if err := protocol.ValidateAgentID(id); err != nil {
			return &routingError{protocol.ErrMalformedFrame, err.Error()}
		}
	}
	return nil
}

// checkTagged refuses a post's tags for anyone it doesn't go to, naming
// each: there would be nowhere for the notice to go. The operator receives
// every room post.
func checkTagged(msg protocol.Message, recipients []protocol.Recipient) *routingError {
	if len(msg.Mentions) == 0 {
		return nil
	}
	if msg.Room == "" {
		return errTagsNeedRoom
	}
	var missing []string
	for _, id := range msg.Mentions {
		if !slices.ContainsFunc(recipients, func(r protocol.Recipient) bool { return r.AgentID == id }) {
			missing = append(missing, "@"+id)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return &routingError{protocol.ErrInvalidMention, strings.Join(missing, ", ") + " can't be tagged: not connected here and in #" + msg.Room + "; nothing was sent"}
}
