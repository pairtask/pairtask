package hub

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// Project rooms (#153): opt-in spaces for a group's discussion. A "*"
// without a room is the Square, everyone, as before; a "*" to a room reaches
// its v9 members and the operator. Direct messages work between anyone.

// joinHelloRooms adds the rooms a v9 hello names; joining is additive.
func (h *Hub) joinHelloRooms(ctx context.Context, c *Client) error {
	if c.ProtocolVersion < protocol.RoomVersion || len(c.JoinRooms) == 0 {
		return nil
	}
	members := make([]store.RoomMember, len(c.JoinRooms))
	for i, room := range c.JoinRooms {
		members[i] = store.RoomMember{Room: room, Agent: c.ID}
	}
	return h.store.JoinRooms(ctx, members...)
}

// noteHelloRooms tells the operator about rooms a v9 hello joined.
func (h *Hub) noteHelloRooms(c *Client) {
	if c.ProtocolVersion >= protocol.RoomVersion && len(c.JoinRooms) > 0 {
		h.emit(protocol.SessionEvent{Kind: protocol.EventRoomsChanged, AgentID: c.ID})
	}
}

// welcomeRooms adds the agent's rooms to a v9 welcome.
func (h *Hub) welcomeRooms(ctx context.Context, c *Client, welcome protocol.Message) protocol.Message {
	if c.ProtocolVersion < protocol.RoomVersion {
		return welcome
	}
	rooms, err := h.store.AgentRooms(ctx, c.ID)
	if err != nil {
		h.log.Error("rooms not read for welcome", "agent_id", c.ID, "error", err)
	}
	welcome.Rooms = rooms
	return welcome
}

// scopeAgentSend decides the room of an agent's "*": the one it names, else
// its parent's, else the Square. Other sends carry no room. Membership is
// checked later, for new sends only, so an accepted retry still reports.
func (h *Hub) scopeAgentSend(ctx context.Context, in *Inbound) *routingError {
	if rerr := h.assignedReplyAudience(ctx, in.Msg); rerr != nil {
		return rerr
	}
	if remoteRoomPost(in.Msg) {
		return nil // a post to a paired workspace's room: its name there (#622)
	}
	if in.Msg.To != protocol.Broadcast {
		in.Msg.Room = ""
		return nil
	}
	room, rerr := h.replyRoom(ctx, in.Msg)
	in.Msg.Room = room
	return rerr
}

// remoteWithoutTo: a message to a paired workspace that needs no
// recipient (#622): a post to one of its rooms, or a reply, which goes
// where its parent came from.
func remoteWithoutTo(msg protocol.Message) bool {
	return msg.Workspace != "" && msg.To == "" && (msg.Room != "" || msg.InReplyTo != "")
}

// remoteRoomPost: an agent's post to a room of the paired workspace it
// names (#622): a workspace and a room, and no recipient.
func remoteRoomPost(msg protocol.Message) bool {
	return msg.Workspace != "" && msg.Room != "" && msg.To == ""
}

// admitRoomPost refuses a new post to a room the sender isn't in.
func (h *Hub) admitRoomPost(ctx context.Context, in Inbound) *routingError {
	if in.Msg.Room == "" || in.Msg.Workspace != "" {
		return nil
	}
	rooms, err := h.store.AgentRooms(ctx, in.From.ID)
	if err != nil {
		return &routingError{protocol.ErrInternal, "rooms unavailable"}
	}
	if !slices.Contains(rooms, in.Msg.Room) {
		return &routingError{protocol.ErrRoomDenied, "join room " + in.Msg.Room + " before posting to it"}
	}
	return nil
}

// replyRoom is a "*" message's room. A reply without a room stays in its
// parent's; a reply naming another room, the Square included, is refused.
func (h *Hub) replyRoom(ctx context.Context, msg protocol.Message) (string, *routingError) {
	room := protocol.RoomScope(msg.Room)
	if msg.InReplyTo == "" {
		return room, nil
	}
	parent, err := h.store.MessageRoom(ctx, msg.InReplyTo)
	if err != nil {
		return "", &routingError{protocol.ErrInternal, "rooms unavailable"}
	}
	if msg.Room == "" {
		return parent, nil
	}
	if room != parent {
		return "", &routingError{protocol.ErrInvalidReply, "a reply stays in its parent's room"}
	}
	return room, nil
}

// roomAudience admits connected agents to a "*": everyone for the Square,
// a room's v9 members otherwise.
func (h *Hub) roomAudience(ctx context.Context, room string) (func(*Client) bool, *routingError) {
	if room == "" {
		return func(*Client) bool { return true }, nil
	}
	members, err := h.store.RoomMembers(ctx, room)
	if err != nil {
		return nil, &routingError{protocol.ErrInternal, "rooms unavailable"}
	}
	return func(c *Client) bool {
		return c.ProtocolVersion >= protocol.RoomVersion && slices.Contains(members, c.ID)
	}, nil
}

// roomFrames are an agent's room requests.
var roomFrames = map[string]bool{protocol.TypeRoomJoin: true, protocol.TypeRoomLeave: true, protocol.TypeRoomList: true}

func (h *Hub) handleRoom(ctx context.Context, clients map[string]*Client, in Inbound) {
	h.enqueue(clients, in.From, h.agentRoom(ctx, in))
}

// agentRoom joins, leaves or lists the agent's rooms and answers with its
// rooms afterwards, always read from the store.
func (h *Hub) agentRoom(ctx context.Context, in Inbound) protocol.Message {
	msg := in.Msg
	if in.From.ProtocolVersion < protocol.RoomVersion {
		return statusError(msg.RequestID, protocol.ErrMalformedFrame, "rooms require protocol_version 9")
	}
	if err := h.changeOwnRoom(ctx, in.From.ID, msg); err != nil {
		return statusError(msg.RequestID, err.code, err.detail)
	}
	rooms, err := h.store.AgentRooms(ctx, in.From.ID)
	if err != nil {
		return statusError(msg.RequestID, protocol.ErrInternal, "rooms unavailable")
	}
	hosted, err := h.agentHostedRooms(ctx, in.From.ID)
	if err != nil {
		return statusError(msg.RequestID, protocol.ErrInternal, "rooms unavailable")
	}
	return protocol.Message{Type: protocol.TypeRoomResult, RequestID: msg.RequestID, Rooms: rooms, MemberRooms: hosted}
}

// agentHostedRooms are the rooms paired workspaces host that agent is in
// (#663), as each told this side.
func (h *Hub) agentHostedRooms(ctx context.Context, agent string) ([]protocol.AgentHostedRoom, error) {
	rows, err := h.store.AgentHostedRooms(ctx, agent)
	out := make([]protocol.AgentHostedRoom, 0, len(rows))
	for _, r := range rows {
		out = append(out, protocol.AgentHostedRoom{Room: r.Room, Workspace: r.Contact, Label: r.Label})
	}
	return out, err
}

func (h *Hub) changeOwnRoom(ctx context.Context, agent string, msg protocol.Message) *routingError {
	if msg.Type == protocol.TypeRoomList {
		return nil
	}
	if err := protocol.ValidateRoomID(msg.Room); err != nil {
		return &routingError{protocol.ErrInvalidRoom, err.Error()}
	}
	if msg.Workspace != "" {
		return h.leaveHostedRoom(ctx, agent, msg)
	}
	var err error
	if msg.Type == protocol.TypeRoomJoin {
		err = h.store.JoinRooms(ctx, store.RoomMember{Room: msg.Room, Agent: agent})
	} else {
		err = h.store.LeaveRoom(ctx, store.RoomMember{Room: msg.Room, Agent: agent})
	}
	if err != nil {
		return &routingError{protocol.ErrInternal, "room change not stored"}
	}
	h.emit(protocol.SessionEvent{Kind: protocol.EventRoomsChanged, AgentID: agent})
	return nil
}

// scopeOperatorSend checks an operator message's room: only a "*" names one,
// and it must exist.
func (h *Hub) scopeOperatorSend(ctx context.Context, msg *protocol.Message, scope store.OperatorScope) *routingError {
	if rerr := h.scopeOperatorRoom(ctx, msg, scope); rerr != nil {
		return rerr
	}
	return canonicalMentions(msg, scope)
}

// scopeOperatorRoom decides a "*" send's room; other sends have none.
func (h *Hub) scopeOperatorRoom(ctx context.Context, msg *protocol.Message, scope store.OperatorScope) *routingError {
	if scope.Kind != store.ScopeAll {
		if protocol.RoomScope(msg.Room) != "" {
			return &routingError{protocol.ErrMalformedFrame, "room applies to \"*\" only"}
		}
		msg.Room = ""
		return nil
	}
	room, rerr := h.replyRoom(ctx, *msg) // a reply stays in its parent's room
	if rerr != nil {
		return rerr
	}
	msg.Room = room
	return nil
}

// requireRoom refuses a new post to a room that doesn't exist. It runs after
// the retry lookup, so a retry of a post accepted before its room was
// deleted still gets the recorded outcome.
func (h *Hub) requireRoom(ctx context.Context, room string) *routingError {
	if room == "" {
		return nil
	}
	exists, err := h.store.RoomExists(ctx, room)
	if err != nil {
		return &routingError{protocol.ErrInternal, "rooms unavailable"}
	}
	if !exists {
		return &routingError{protocol.ErrInvalidRoom, "no room " + room}
	}
	return nil
}

// operatorRoom audits local room changes and both kinds of room listing.
func (h *Hub) operatorRoom(ctx context.Context, _ map[string]*Client, req operatorRequest) protocol.Message {
	msg := req.msg
	if msg.RoomOp == protocol.RoomOpWaiting || msg.RoomOp == protocol.RoomOpSeen {
		return h.roomsWaiting(ctx, msg)
	}
	auditID, err := h.store.RecordOperatorAudit(ctx, store.OperatorAudit{Action: "room " + msg.RoomOp, PrincipalUID: req.uid, MessageID: msg.MessageID, Scope: msg.Room, Result: store.AuditPending})
	if err != nil {
		return (&routingError{protocol.ErrInternal, "operator audit unavailable; rooms unchanged"}).frame(msg.MessageID)
	}
	if msg.RoomOp == protocol.RoomOpHostedRooms {
		return h.hostedRooms(ctx, msg, auditID)
	}
	if rerr := h.changeRooms(ctx, msg); rerr != nil {
		h.finishAudit(ctx, auditID, store.AuditOutcome{Result: store.AuditRejected, Detail: rerr.code})
		return rerr.frame(msg.MessageID)
	}
	list, err := h.operatorRooms(ctx)
	if err != nil {
		h.finishAudit(ctx, auditID, store.AuditOutcome{Result: store.AuditRejected, Detail: protocol.ErrInternal})
		return (&routingError{protocol.ErrInternal, "rooms unavailable"}).frame(msg.MessageID)
	}
	h.finishAudit(ctx, auditID, store.AuditOutcome{Result: store.AuditAccepted})
	list = fitRoomList(list, msg.MessageID)
	return protocol.Message{Type: protocol.TypeOperatorRoomResult, MessageID: msg.MessageID, RoomList: &list}
}

// fitRoomList keeps the listing within one frame: rooms are dropped from
// the end, the total and the truncation flag keeping the omission visible.
func fitRoomList(list protocol.RoomList, id string) protocol.RoomList {
	for len(list.Rooms) > 0 {
		data, err := json.Marshal(protocol.Message{Type: protocol.TypeOperatorRoomResult, MessageID: id, RoomList: &list})
		if err != nil || len(data)+snapshotReserve <= protocol.MaxFrameBytes {
			return list
		}
		list.Rooms, list.Truncated = list.Rooms[:len(list.Rooms)-1], true
	}
	return list
}

func (h *Hub) changeRooms(ctx context.Context, msg protocol.Message) *routingError {
	op, ok := roomOps[msg.RoomOp]
	if !ok {
		return &routingError{protocol.ErrMalformedFrame, "room_op must be list, create, add, remove, delete, leave_hosted, add_person, remove_person, hosted_rooms, waiting or seen"}
	}
	if rerr := membershipPins(msg); rerr != nil {
		return rerr
	}
	if rerr := op.check(msg); rerr != nil {
		return rerr
	}
	if err := op.apply(h, ctx, msg); err != nil {
		var rerr *routingError
		if errors.As(err, &rerr) {
			return rerr
		}
		return &routingError{protocol.ErrInternal, "room change not stored"}
	}
	if msg.RoomOp != protocol.RoomOpList {
		h.emit(protocol.SessionEvent{Kind: protocol.EventRoomsChanged, AgentID: msg.AgentID})
		h.tellRoomMembers(ctx, msg.Room)
	}
	return nil
}

// membershipPins refuses a pairing or membership named anywhere but on
// this workspace's person leaving a paired machine's room (#664): only
// that leave is checked against the membership its client showed.
func membershipPins(msg protocol.Message) *routingError {
	if msg.ContactEpoch == 0 && msg.RoomGen == 0 {
		return nil
	}
	if msg.RoomOp != protocol.RoomOpLeaveHosted || !msg.RoomPerson || msg.ContactEpoch < 0 {
		return &routingError{protocol.ErrMalformedFrame, "contact_epoch and room_gen name a membership only on leave_hosted with person"}
	}
	return nil
}

// tellRoomMembers asks for a session with every paired workspace that is,
// or was told it is, in room: whatever changed, its new membership is
// reconciled and told at that session (#663).
func (h *Hub) tellRoomMembers(ctx context.Context, room string) {
	if room == "" {
		return
	}
	contacts, err := h.store.RoomMemberContacts(ctx, room)
	if err != nil {
		return // told at the next session anyway
	}
	for _, c := range contacts {
		h.SyncMessages(c)
	}
}

type roomOp struct {
	check func(protocol.Message) *routingError
	apply func(h *Hub, ctx context.Context, msg protocol.Message) error
}

var roomOps = map[string]roomOp{
	protocol.RoomOpList: {noRoomArgs, func(*Hub, context.Context, protocol.Message) error { return nil }},
	protocol.RoomOpCreate: {roomArg, func(h *Hub, ctx context.Context, msg protocol.Message) error {
		_, err := h.store.CreateRoom(ctx, msg.Room)
		return err
	}},
	protocol.RoomOpAdd: {memberArgs, func(h *Hub, ctx context.Context, msg protocol.Message) error {
		member, remote, err := h.remoteMember(ctx, msg)
		switch {
		case err != nil:
			return err
		case remote:
			return remoteRoomRefusal(h.store.JoinRemoteRoom(ctx, member))
		}
		return h.store.JoinRooms(ctx, store.RoomMember{Room: msg.Room, Agent: msg.AgentID})
	}},
	protocol.RoomOpRemove: {memberArgs, func(h *Hub, ctx context.Context, msg protocol.Message) error {
		member, remote, err := h.remoteMember(ctx, msg)
		switch {
		case err != nil:
			return err
		case remote:
			return h.store.LeaveRemoteRoom(ctx, member)
		}
		return h.store.LeaveRoom(ctx, store.RoomMember{Room: msg.Room, Agent: msg.AgentID})
	}},
	protocol.RoomOpDelete:       {roomOnly, deleteRoom},
	protocol.RoomOpLeaveHosted:  {leaveHostedArgs, operatorLeaveHosted},
	protocol.RoomOpAddPerson:    {personArgs, addRoomPerson},
	protocol.RoomOpRemovePerson: {personArgs, removeRoomPerson},
}

// remoteMember is the paired workspace's agent operator_room names with
// contact_key, or with workspace by its key or name (#622): its own
// record, never a local agent by name. remote is false for a local agent.
func (h *Hub) remoteMember(ctx context.Context, msg protocol.Message) (store.RemoteRoomMember, bool, error) {
	member := store.RemoteRoomMember{Room: msg.Room, Contact: msg.ContactKey, Agent: msg.AgentID}
	if member.Contact != "" || msg.Workspace == "" {
		return member, member.Contact != "", nil
	}
	contact, err := h.store.ResolveWorkspace(ctx, msg.Workspace)
	if err != nil {
		return member, true, &routingError{protocol.ErrRoomRemote, workspaceRefusal(msg.Workspace, err)}
	}
	member.Contact = contact
	return member, true, nil
}

// workspaceRefusal says why a workspace named for a room member resolves
// to no contact.
func workspaceRefusal(name string, err error) string {
	if errors.Is(err, store.ErrAmbiguousWorkspace) {
		return "more than one paired workspace is called " + name + "; name it by its key"
	}
	return "no paired workspace called " + name + "; for a local agent whose ID contains @, use --local"
}

// remoteRoomRefusals are why a paired workspace's agent can't join, as the
// operator is told.
var remoteRoomRefusals = []struct {
	err  error
	text string
}{
	{store.ErrNotSharedHere, "that workspace doesn't share this agent with you"},
	{store.ErrRoomPeerTooOld, "that workspace runs an older Pairtask without rooms; it needs to upgrade first"},
	{store.ErrRoomPeopleUnsupported, "that workspace runs an older Pairtask without people in rooms; it needs to upgrade first"},
	{store.ErrPaused, "that workspace is paused; resume it first"},
	{store.ErrUnpaired, "that workspace is unpaired"},
	{messaging.ErrUnknownContact, "no paired workspace with that key"},
}

// remoteRoomRefusal is err as the operator hears it.
func remoteRoomRefusal(err error) error {
	for _, r := range remoteRoomRefusals {
		if errors.Is(err, r.err) {
			return &routingError{protocol.ErrRoomRemote, r.text}
		}
	}
	return err
}

// deleteRoom refuses an unknown room, so a typo is reported rather than
// accepted as already gone.
func deleteRoom(h *Hub, ctx context.Context, msg protocol.Message) error {
	existed, err := h.store.DeleteRoom(ctx, msg.Room)
	if err == nil && !existed {
		return &routingError{protocol.ErrInvalidRoom, "no such room"}
	}
	return err
}

// roomOnly is a room and no agent.
func roomOnly(msg protocol.Message) *routingError {
	if msg.AgentID != "" {
		return &routingError{protocol.ErrMalformedFrame, "delete takes a room, not an agent_id"}
	}
	return roomArg(msg)
}

func noRoomArgs(msg protocol.Message) *routingError {
	if msg.Room != "" || msg.AgentID != "" {
		return &routingError{protocol.ErrMalformedFrame, "list takes no room or agent_id"}
	}
	return nil
}

func roomArg(msg protocol.Message) *routingError {
	if err := protocol.ValidateRoomID(msg.Room); err != nil {
		return &routingError{protocol.ErrInvalidRoom, err.Error()}
	}
	return nil
}

func memberArgs(msg protocol.Message) *routingError {
	if err := protocol.ValidateAgentID(msg.AgentID); err != nil {
		return &routingError{protocol.ErrMalformedFrame, err.Error()}
	}
	return roomArg(msg)
}
