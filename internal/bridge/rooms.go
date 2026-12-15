package bridge

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/protocol"
)

// RoomsResult is the agent's rooms after a room call: its rooms here, and
// the rooms paired workspaces host that it is in (#663).
type RoomsResult struct {
	Rooms       []string                   `json:"rooms"`
	HostedRooms []protocol.AgentHostedRoom `json:"hosted_rooms"`
}

type roomClient interface {
	Room(context.Context, protocol.Message) (RoomsResult, error)
}

const roomsMeaning = " Rooms are opt-in spaces for a group's discussion: send to \"*\" with room R to reach R's members and the operator; \"*\" without a room is the Square, everyone. Direct messages work with anyone."

func addRoomTools(s *mcp.Server, c roomClient) {
	type roomArgs struct {
		Room string `json:"room" jsonschema:"Room name: 1 to 64 of a-z, 0-9 and -"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "join_room", Description: "Join a room, creating it if it doesn't exist; your other rooms stay." + roomsMeaning},
		func(ctx context.Context, _ *mcp.CallToolRequest, args roomArgs) (*mcp.CallToolResult, RoomsResult, error) {
			out, err := c.Room(ctx, protocol.Message{Type: protocol.TypeRoomJoin, Room: args.Room})
			return nil, out, err
		})
	type leaveArgs struct {
		Room      string `json:"room" jsonschema:"Room name: 1 to 64 of a-z, 0-9 and -"`
		Workspace string `json:"workspace,omitempty" jsonschema:"Leave this paired workspace's room instead of one here: its key or name, as the workspaces tool lists it, or as a room post from it names it. Only you leave; your rooms here stay."`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "leave_room", Description: "Leave a room; messages already delivered to you stay. With workspace, leave a room a paired workspace added you to: its host takes you out at the next connection, and nothing adds you back unless its operator adds you again." + roomsMeaning},
		func(ctx context.Context, _ *mcp.CallToolRequest, args leaveArgs) (*mcp.CallToolResult, RoomsResult, error) {
			out, err := c.Room(ctx, protocol.Message{Type: protocol.TypeRoomLeave, Room: args.Room, Workspace: args.Workspace})
			return nil, out, err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "list_rooms", Description: "List the rooms you are in, as the broker has them now: rooms here, and under hosted_rooms the rooms of paired workspaces you were added to, each with the host's workspace key (post there with send's workspace and room)." + roomsMeaning},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, RoomsResult, error) {
			out, err := c.Room(ctx, protocol.Message{Type: protocol.TypeRoomList})
			return nil, out, err
		})
}

var errRoomsUnsupported = errors.New("rooms are unsupported by this broker (protocol version 9 required); upgrade the broker")

var errRemoteLeaveUnsupported = fmt.Errorf("leaving another workspace's room needs a broker at protocol version %d; upgrade the broker", protocol.RemoteLeaveVersion)

// carriesRoom refuses a room frame the broker's version can't take as
// meant.
func (c *Client) carriesRoom(msg protocol.Message) error {
	if c.protocolVersion < protocol.RoomVersion {
		return errRoomsUnsupported
	}
	if msg.Workspace != "" && c.protocolVersion < protocol.RemoteLeaveVersion {
		// An older broker would read it as a room here by that name.
		return errRemoteLeaveUnsupported
	}
	return nil
}

// Room sends one room frame and waits for its correlated answer.
func (c *Client) Room(ctx context.Context, msg protocol.Message) (RoomsResult, error) {
	if err := c.carriesRoom(msg); err != nil {
		return RoomsResult{}, err
	}
	msg.RequestID = uuid.NewString()
	reply, err := c.expect(msg.RequestID)
	if err != nil {
		return RoomsResult{}, err
	}
	defer c.forget(msg.RequestID)
	if err := c.writeFrame(ctx, msg); err != nil {
		return RoomsResult{}, err
	}
	out, err := c.awaitStatus(ctx, reply)
	if err != nil {
		return RoomsResult{}, err
	}
	if out.Type == protocol.TypeError {
		return RoomsResult{}, fmt.Errorf("%s: %s", out.Code, out.Detail)
	}
	rooms, hosted := out.Rooms, out.MemberRooms
	if rooms == nil {
		rooms = []string{}
	}
	if hosted == nil {
		hosted = []protocol.AgentHostedRoom{}
	}
	return RoomsResult{Rooms: rooms, HostedRooms: hosted}, nil
}

func (c *LazyClient) Room(ctx context.Context, msg protocol.Message) (RoomsResult, error) {
	client, err := c.connection(ctx)
	if err != nil {
		return RoomsResult{}, err
	}
	return client.Room(ctx, msg)
}

// checkRoom refuses a room on anything but "*", or against a broker without
// rooms, rather than letting the broker ignore it and post to everyone.
func (c *Client) checkRoom(request SendRequest) error {
	if protocol.RoomScope(request.Room) == "" {
		return nil
	}
	if request.remoteWithoutTo() {
		return nil // a paired workspace's room: that workspace checks it (#622)
	}
	if request.To != protocol.Broadcast {
		return errors.New("room applies to \"*\", or with workspace and no to, to that workspace's room")
	}
	if c.protocolVersion < protocol.RoomVersion {
		return errRoomsUnsupported
	}
	return nil
}
