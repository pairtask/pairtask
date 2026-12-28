package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/chatcmd"
	"github.com/pairtask/pairtask/internal/desktop"
	"github.com/pairtask/pairtask/internal/protocol"
)

// People in rooms for the app (#643): one request in, one answer out, as
// JSON, through the running node's operator socket. The app lists the
// rooms here with their members, makes or deletes a room, adds or removes
// an agent of this machine's or of a paired machine's (#656), adds or
// removes a paired machine's person by its key, reads the rooms of a
// paired machine's this side's person is in, and leaves one of them as
// this side's person.
// None of it is an MCP tool, so no agent session connected to the node
// can do it. The socket is open to any process of the same user, as the
// chat's is; this proves no click.

// roomsRequest is one request from the app.
type roomsRequest struct {
	Op      string `json:"op"`
	Room    string `json:"room,omitempty"`
	Contact string `json:"contact,omitempty"`
	Agent   string `json:"agent,omitempty"`
	// Pairing and Gen are the membership a leave was clicked in, as
	// hosted listed it (#664); 0 for the current one.
	Pairing int64  `json:"pairing,omitempty"`
	Gen     uint64 `json:"gen,omitempty"`
	// Through is how far a room's tags were seen, as waiting listed it.
	Through uint64 `json:"through,omitempty"`
}

// Whether an op takes a field: never, always, or either way.
const (
	never = iota
	always
	either
)

// roomsOp is what one op the app may name sends, and what it takes: a
// room, a paired machine by its key, an agent. An agent with a machine is
// that machine's agent; without one, this machine's own.
type roomsOp struct {
	roomOp               string
	room, machine, agent int
	leave                bool // this side's person leaves the machine's room
	seen                 bool // it notes what this side's person saw of the room
}

// roomsOps are the only operations this command sends, by the name the
// app gives each.
var roomsOps = map[string]roomsOp{
	"list":          {roomOp: protocol.RoomOpList},
	"create":        {roomOp: protocol.RoomOpCreate, room: always},
	"delete":        {roomOp: protocol.RoomOpDelete, room: always},
	"add":           {roomOp: protocol.RoomOpAdd, room: always, machine: either, agent: always},
	"remove":        {roomOp: protocol.RoomOpRemove, room: always, machine: either, agent: always},
	"add_person":    {roomOp: protocol.RoomOpAddPerson, room: always, machine: always},
	"remove_person": {roomOp: protocol.RoomOpRemovePerson, room: always, machine: always},
	"leave":         {roomOp: protocol.RoomOpLeaveHosted, room: always, machine: always, leave: true},
	"hosted":        {roomOp: protocol.RoomOpHostedRooms, machine: always},
	"waiting":       {roomOp: protocol.RoomOpWaiting},
	"seen":          {roomOp: protocol.RoomOpSeen, room: always, machine: either, seen: true},
}

// roomsAnswer is what the app gets back: the rooms here as they stand,
// or for hosted the machine's rooms this side's person or agents are in; or why the
// request wasn't carried out. Either list is written as itself, its rooms
// under "rooms", as person-keys writes its keys.
type roomsAnswer struct {
	Rooms   *protocol.RoomList
	Hosted  *protocol.HostedRoomList
	Waiting *protocol.RoomsWaiting // for waiting and seen
}

// value is what is written: the list read, or nil for none.
func (a roomsAnswer) value() any {
	if a.Hosted != nil {
		return a.Hosted
	}
	if a.Waiting != nil {
		return a.Waiting
	}
	return a.Rooms
}

// roomMessage is the operator_room request r asks for; an op or a field
// it doesn't take is refused here, before anything is sent.
func (r roomsRequest) roomMessage() (protocol.Message, error) {
	op, ok := roomsOps[r.Op]
	if !ok {
		return protocol.Message{}, fmt.Errorf("unknown op %q", r.Op)
	}
	if err := op.check(r); err != nil {
		return protocol.Message{}, err
	}
	return protocol.Message{Type: protocol.TypeOperatorRoom, MessageID: uuid.NewString(), RoomOp: op.roomOp,
		Room: r.Room, ContactKey: r.Contact, AgentID: r.Agent, RoomPerson: op.leave, ContactEpoch: r.Pairing, RoomGen: r.Gen, Seq: r.Through}, nil
}

// check: the room, the machine and the agent exactly as the op takes
// them, each valid; a machine only by its whole key.
func (op roomsOp) check(r roomsRequest) error {
	if !op.takes(r) || !op.takesPins(r) {
		return errors.New("the request names a room, machine or agent its op doesn't take, or lacks one it needs")
	}
	return errors.Join(validIf(r.Room, protocol.ValidateRoomID), validIf(r.Contact, validMachine), validIf(r.Agent, protocol.ValidateAgentID))
}

// takesPins: a membership is named only on a leave, and never below 0
// (#664); what was seen names one too, and how far.
func (op roomsOp) takesPins(r roomsRequest) bool {
	if op.seen {
		return r.Pairing >= 0
	}
	if r.Through != 0 {
		return false
	}
	if r.Pairing < 0 {
		return false
	}
	return op.leave || r.Pairing == 0 && r.Gen == 0
}

// takes: r has exactly the fields the op takes.
func (op roomsOp) takes(r roomsRequest) bool {
	return taken(op.room, r.Room) && taken(op.machine, r.Contact) && taken(op.agent, r.Agent)
}

// taken: value is there or not as takes says.
func taken(takes int, value string) bool {
	return takes == either || (takes == always) == (value != "")
}

// validIf checks a field that is there.
func validIf(value string, valid func(string) error) error {
	if value == "" {
		return nil
	}
	return valid(value)
}

func validMachine(key string) error {
	if !wholeKey(key) {
		return errors.New("a machine is named by its whole key")
	}
	return nil
}

// wholeKey: "sha256:" and 64 lower-case hex digits.
func wholeKey(key string) bool {
	digest, ok := strings.CutPrefix(key, "sha256:")
	return ok && len(digest) == 64 && strings.Trim(digest, "0123456789abcdef") == ""
}

// rooms sends the request and answers what it read after it.
func (f groupsFlags) rooms(in io.Reader) (roomsAnswer, error) {
	r, err := readDesktopRequest[roomsRequest](in)
	if err != nil {
		return roomsAnswer{}, err
	}
	m, err := r.roomMessage()
	if err != nil {
		return roomsAnswer{}, err
	}
	dir, err := dataDir(f.dir)
	if err != nil {
		return roomsAnswer{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), f.timeout)
	defer cancel()
	resp, err := chatcmd.Request(ctx, desktop.OperatorSocketPath(dir), m)
	if err != nil {
		return roomsAnswer{}, err
	}
	return roomsResponse(m, resp)
}

// roomsResponse is what the answer to m carries: the rooms here, or for
// hosted the machine's rooms this side's person or agents are in; or why it carries
// neither.
func roomsResponse(m, resp protocol.Message) (roomsAnswer, error) {
	if resp.Type == protocol.TypeError {
		return roomsAnswer{}, errors.New(resp.Detail)
	}
	if resp.Type != protocol.TypeOperatorRoomResult || resp.MessageID != m.MessageID {
		return roomsAnswer{}, errors.New("missing or unexpected rooms response")
	}
	switch m.RoomOp {
	case protocol.RoomOpHostedRooms:
		return hostedAnswer(m, resp)
	case protocol.RoomOpWaiting, protocol.RoomOpSeen:
		if resp.RoomsWaiting != nil {
			return roomsAnswer{Waiting: resp.RoomsWaiting}, nil
		}
	default:
		if resp.RoomList != nil {
			return roomsAnswer{Rooms: resp.RoomList}, nil
		}
	}
	return roomsAnswer{}, errors.New("missing or unexpected rooms response")
}

// hostedAnswer is the hosted rooms, for the machine asked about only.
func hostedAnswer(m, resp protocol.Message) (roomsAnswer, error) {
	h := resp.HostedRooms
	if h == nil || h.Contact != m.ContactKey {
		return roomsAnswer{}, errors.New("missing or unexpected hosted rooms response")
	}
	return roomsAnswer{Hosted: h}, nil
}

func runRooms(args []string, in io.Reader, out, stderr io.Writer) error {
	f, err := desktopCommand("rooms").parse(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	answer, err := f.rooms(in)
	result := answer.value()
	if err != nil {
		result = map[string]string{"error": err.Error()}
	}
	return errors.Join(err, json.NewEncoder(out).Encode(result))
}
