package hub

import (
	"context"
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// An agent's tags in a room (v38): who it wants to look at its post. They
// ask for attention and nothing more, so nothing here reaches the paths an
// operator's tags take to assign a reply (assignments.go), and the post's
// audience stays as it was frozen.

// checkAgentMentions admits tags from v38 on a post to everyone or a room
// here, which roomTags then wants to be a room, and on a post to a room
// another workspace hosts, where only its person can be tagged.
func checkAgentMentions(msg protocol.Message, version int) *routingError {
	switch {
	case len(msg.Mentions) == 0:
		return nil
	case version < protocol.AgentMentionsVersion:
		return &routingError{protocol.ErrMalformedFrame, "mentions are operator-only"}
	case msg.Workspace != "":
		return checkHostTag(msg)
	case msg.To != protocol.Broadcast:
		return errTagsNeedRoom
	case len(canonicalTags(msg.Mentions)) > protocol.MaxMentions:
		return &routingError{protocol.ErrInvalidMention, "at most 16 mentions"}
	}
	return checkTagIDs(msg.Mentions)
}

// errTagsNeedRoom: tags go with a post to a room.
var errTagsNeedRoom = &routingError{protocol.ErrInvalidMention, "mentions go with a post to a room: set to to \"*\" and room, or workspace and room"}

// checkHostTag: a post to another workspace's room can tag its person, as
// operator, and nobody else yet.
func checkHostTag(msg protocol.Message) *routingError {
	if msg.To != "" {
		return errTagsNeedRoom
	}
	if !slices.Equal(canonicalTags(msg.Mentions), []string{protocol.OperatorID}) {
		return &routingError{protocol.ErrInvalidMention, "in a room another workspace hosts you can tag only its person: mentions [\"operator\"]"}
	}
	return nil
}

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

// taggedPeople are the guests' people a post here tags, by contact, each
// as its sender wrote it. A tag for anyone the post doesn't go to refuses
// it, naming each: there would be nowhere for the notice to go. This
// workspace's operator receives every room post.
func (h *Hub) taggedPeople(ctx context.Context, msg protocol.Message, recipients []protocol.Recipient) (map[string]string, *routingError) {
	if len(msg.Mentions) == 0 {
		return nil, nil
	}
	if msg.Room == "" {
		return nil, errTagsNeedRoom
	}
	people := map[string]string{}
	var missing []string
	for _, tag := range msg.Mentions {
		contact, rerr := h.guestPerson(ctx, roomTag{msg.Room, tag})
		here := slices.ContainsFunc(recipients, func(r protocol.Recipient) bool { return r.AgentID == tag })
		switch {
		case rerr != nil:
			return nil, rerr
		case contact != "":
			people[contact] = tag
		case !here:
			missing = append(missing, "@"+tag)
		}
	}
	return people, notInRoom(msg, missing)
}

// roomTag is a tag as written, in a post to room.
type roomTag struct{ room, tag string }

// guestPerson is the contact whose person a tag names as
// operator@WORKSPACE, by key or name, and who is in the room; "" for a tag
// that names none.
func (h *Hub) guestPerson(ctx context.Context, t roomTag) (string, *routingError) {
	workspace, ok := strings.CutPrefix(t.tag, protocol.OperatorID+"@")
	if !ok {
		return "", nil
	}
	contact, err := h.store.ResolveWorkspace(ctx, workspace)
	if err != nil {
		return "", nil
	}
	in, err := h.store.RoomHasPerson(ctx, t.room, contact)
	if err != nil {
		return "", &routingError{protocol.ErrInternal, "rooms unavailable"}
	}
	if !in {
		return "", nil
	}
	return contact, h.noSuchAgent(ctx, t)
}

// noSuchAgent refuses a tag for a guest's person that is also the whole ID
// of an agent known here, connected or not: its sender could mean either.
func (h *Hub) noSuchAgent(ctx context.Context, t roomTag) *routingError {
	known, err := h.store.KnownDurableAgent(ctx, t.tag)
	if err != nil {
		return &routingError{protocol.ErrInternal, "cannot tell whether an agent has that ID"}
	}
	if known {
		return &routingError{protocol.ErrInvalidMention, "@" + t.tag + " is an agent here and a workspace's person: tag the person by the workspace's key"}
	}
	return nil
}

// notInRoom refuses a post whose tags name someone it doesn't go to.
func notInRoom(msg protocol.Message, missing []string) *routingError {
	if len(missing) == 0 {
		return nil
	}
	return &routingError{protocol.ErrInvalidMention, strings.Join(missing, ", ") + " can't be tagged: not in #" + msg.Room + ", or not connected; nothing was sent"}
}
