package hub

import (
	"context"
	"errors"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// leaveHostedRoom is an agent leaving a room a paired workspace hosts
// (#643): room_leave with workspace. Only the agent that asks leaves, and
// only that workspace's room: rooms here, by the same name or not, stay
// as they are. The leave goes at the next session with that workspace;
// its host takes the agent out.
func (h *Hub) leaveHostedRoom(ctx context.Context, agent string, msg protocol.Message) *routingError {
	if msg.Type != protocol.TypeRoomLeave {
		return &routingError{protocol.ErrMalformedFrame, "workspace names another workspace's room only for room_leave"}
	}
	contact, err := h.store.ResolveWorkspace(ctx, msg.Workspace)
	if err != nil {
		return &routingError{protocol.ErrRoomRemote, workspaceRefusal(msg.Workspace, err)}
	}
	err = h.store.LeaveHostedRoom(ctx, store.RoomLeave{Contact: contact, Room: msg.Room, Agent: agent}, h.authority.now())
	if err != nil {
		return leaveRefusal(err)
	}
	h.SyncMessages(contact)
	return nil
}

// leaveRefusal is why a leave wasn't queued, as the agent is told.
func leaveRefusal(err error) *routingError {
	for _, plain := range []error{store.ErrRoomLeavesUnsupported, store.ErrRoomLeavesFull, store.ErrInvalidRoomLeave, store.ErrNotInHostedRoom, store.ErrRoomPeopleUnsupported} {
		if errors.Is(err, plain) {
			return &routingError{protocol.ErrRoomRemote, err.Error()}
		}
	}
	if rerr, ok := pauseRefusal(err); ok {
		return rerr
	}
	var rerr *routingError
	if errors.As(remoteRoomRefusal(err), &rerr) {
		return rerr
	}
	return &routingError{protocol.ErrInternal, "leave not stored"}
}

// operatorLeaveHosted is the operator taking one of this workspace's
// agents out of a room the paired workspace hosts: the same leave the
// agent can send itself.
func operatorLeaveHosted(h *Hub, ctx context.Context, msg protocol.Message) error {
	contact := msg.ContactKey
	if contact == "" {
		var err error
		if contact, err = h.store.ResolveWorkspace(ctx, msg.Workspace); err != nil {
			return &routingError{protocol.ErrRoomRemote, workspaceRefusal(msg.Workspace, err)}
		}
	}
	leave := store.RoomLeave{Contact: contact, Room: msg.Room, Agent: msg.AgentID, Person: msg.RoomPerson, Epoch: msg.ContactEpoch, Gen: msg.RoomGen}
	if err := h.store.LeaveHostedRoom(ctx, leave, h.authority.now()); err != nil {
		return leaveRefusal(err)
	}
	h.SyncMessages(contact)
	return nil
}
