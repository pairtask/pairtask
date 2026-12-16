package hub

import (
	"context"
	"errors"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// People in rooms (#643): the operator adds a paired workspace's person
// to a room here, apart from its agents, or takes it out; and this
// workspace's person posts to, or leaves, a room a paired workspace
// hosts. Neither is an agent: agent_id is refused, and no MCP tool does
// either.

// personArgs is a room and a paired workspace, by contact_key or
// workspace, and no agent.
func personArgs(msg protocol.Message) *routingError {
	if msg.AgentID != "" {
		return &routingError{protocol.ErrMalformedFrame, msg.RoomOp + " takes a workspace's person, not an agent_id"}
	}
	if msg.ContactKey == "" && msg.Workspace == "" {
		return &routingError{protocol.ErrMalformedFrame, msg.RoomOp + " names the paired workspace by contact_key or workspace"}
	}
	return roomArg(msg)
}

// roomContact is the paired workspace operator_room names, by its key or
// by workspace.
func (h *Hub) roomContact(ctx context.Context, msg protocol.Message) (string, error) {
	if msg.ContactKey != "" {
		return msg.ContactKey, nil
	}
	contact, err := h.store.ResolveWorkspace(ctx, msg.Workspace)
	if err != nil {
		return "", &routingError{protocol.ErrRoomRemote, workspaceRefusal(msg.Workspace, err)}
	}
	return contact, nil
}

// addRoomPerson adds the workspace's person to the room.
func addRoomPerson(h *Hub, ctx context.Context, msg protocol.Message) error {
	contact, err := h.roomContact(ctx, msg)
	if err != nil {
		return err
	}
	return remoteRoomRefusal(h.store.AddRoomPerson(ctx, msg.Room, contact))
}

// removeRoomPerson takes the workspace's person out of the room.
func removeRoomPerson(h *Hub, ctx context.Context, msg protocol.Message) error {
	contact, err := h.roomContact(ctx, msg)
	if err != nil {
		return err
	}
	return h.store.RemoveRoomPerson(ctx, msg.Room, contact)
}

// leaveHostedArgs is an agent's leave, or with person this workspace's
// person's.
func leaveHostedArgs(msg protocol.Message) *routingError {
	if msg.RoomPerson {
		return personArgs(msg)
	}
	return memberArgs(msg)
}

// contactRoomPost is this workspace's person posting to a room the
// contact hosts: queued for the host, which checks the membership again.
func (h *Hub) contactRoomPost(ctx context.Context, req operatorRequest, auditID int64) (protocol.Message, error) {
	msg := req.msg
	if err := protocol.ValidateRoomID(msg.Room); err != nil {
		return protocol.Message{}, &routingError{protocol.ErrInvalidRoom, err.Error()}
	}
	sent, err := h.store.OperatorRoomPost(ctx, store.RoomPost{OperationID: msg.MessageID, Contact: msg.ContactKey, Room: msg.Room,
		Text: msg.ContactText, Epoch: msg.ContactEpoch, Gen: msg.RoomGen, InReplyTo: msg.InReplyTo, AuditID: auditID, Now: h.contactNow()})
	if err != nil {
		return protocol.Message{}, roomPostRefusal(err)
	}
	h.SyncMessages(msg.ContactKey)
	if !sent.Replayed {
		h.MessagesChanged(msg.ContactKey)
	}
	view := versionedView(contactMessageView(sent.Row), msg.ProtocolVersion)
	return protocol.Message{Type: protocol.TypeOperatorContactResult, MessageID: msg.MessageID, ContactKey: msg.ContactKey,
		ContactOp: msg.ContactOp, ContactMessage: &view}, nil
}

// roomPostRefusal is why a person's post wasn't queued, as the operator
// hears it.
func roomPostRefusal(err error) error {
	for _, plain := range []error{store.ErrNotInHostedRoom, store.ErrNotFromRoom, store.ErrRoomPeopleUnsupported, store.ErrRoomsUnsupported} {
		if errors.Is(err, plain) {
			return &routingError{protocol.ErrRoomRemote, err.Error()}
		}
	}
	return err
}
