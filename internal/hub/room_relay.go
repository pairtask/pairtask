package hub

import (
	"context"
	"slices"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// Relaying a room post to paired workspaces' members of the room (#622):
// one copy per workspace, to its members there, the post's own author
// excluded. A copy that can't be queued (that workspace paused, or the
// sender not shared there) is skipped for that workspace and logged; the
// post stands here either way.

// relayRoomPost sends msg, persisted already as a post to its room, on to
// the room's remote members. author is the guest member who wrote it, nil
// for this side's own post; assigned are the remote members its tags
// assign, by tag.
func (h *Hub) relayRoomPost(ctx context.Context, msg protocol.Message, author *store.RemoteRoomMember, assigned map[string]store.RemoteRoomMember) {
	for _, c := range h.roomCopies(ctx, msg, author, assigned) {
		if err := h.store.QueueRoomCopy(ctx, c); err != nil {
			h.log.Info("room copy not queued", "room", msg.Room, "contact", c.Contact, "err", err)
			continue
		}
		h.SyncMessages(c.Contact)
	}
}

// roomCopies are a room post's copies, one per workspace with members in
// its room; none for a post that isn't a room's, has no text, or has no
// remote members.
func (h *Hub) roomCopies(ctx context.Context, msg protocol.Message, author *store.RemoteRoomMember, assigned map[string]store.RemoteRoomMember) []store.RoomCopy {
	members := h.remoteMembersOf(ctx, msg.Room)
	text, ok := payloadText(msg.Payload)
	if len(members) == 0 || !ok {
		return nil // only text posts travel to a paired workspace
	}
	wireAuthor, err := h.roomAuthor(ctx, author)
	if err != nil {
		return nil
	}
	var sealer store.PeerSealer
	if wireAuthor == nil && msg.From != protocol.OperatorID {
		sealer = h.peerSealer(ctx) // the broker key signs only for this side's agents
	}
	var copies []store.RoomCopy
	for contact, to := range copyAudience(members, author) {
		copies = append(copies, store.RoomCopy{Contact: contact, To: to, Msg: msg, Text: text, Author: wireAuthor,
			Assigned: assignedAt(assigned, contact), Now: time.Now(), Sealer: sealer})
	}
	return copies
}

// remoteMembersOf are a room's remote members; none for no room, or when
// they can't be read.
func (h *Hub) remoteMembersOf(ctx context.Context, room string) []store.RemoteRoomMember {
	if room == "" || h.store == nil {
		return nil
	}
	members, err := h.store.RemoteRoomMembers(ctx, room)
	if err != nil {
		return nil
	}
	return members
}

// copyAudience is each workspace's members of the room, the author
// excluded, by contact.
func copyAudience(members []store.RemoteRoomMember, author *store.RemoteRoomMember) map[string][]string {
	out := map[string][]string{}
	for _, m := range members {
		if !wrote(author, m) {
			out[m.Contact] = append(out[m.Contact], m.Agent)
		}
	}
	return out
}

// wrote: member m is the post's author.
func wrote(author *store.RemoteRoomMember, m store.RemoteRoomMember) bool {
	return author != nil && store.RemoteRoomMember{Contact: m.Contact, Agent: m.Agent} == store.RemoteRoomMember{Contact: author.Contact, Agent: author.Agent}
}

// roomAuthor is a guest author as the wire names it, with what this side
// calls its workspace; nil for this side's own post.
func (h *Hub) roomAuthor(ctx context.Context, author *store.RemoteRoomMember) (*messaging.RoomAuthor, error) {
	if author == nil {
		return nil, nil
	}
	label, err := h.store.ContactLabel(ctx, author.Contact)
	if err != nil {
		return nil, err
	}
	return &messaging.RoomAuthor{Contact: author.Contact, Label: label, Agent: author.Agent}, nil
}

// assignedAt are the assigned members of one workspace, sorted.
func assignedAt(assigned map[string]store.RemoteRoomMember, contact string) []string {
	var agents []string
	for _, m := range assigned {
		if m.Contact == contact {
			agents = append(agents, m.Agent)
		}
	}
	slices.Sort(agents)
	return slices.Compact(agents)
}
