package messaging

import (
	"time"
)

// Leaving another workspace's room (#643), version 17. A room's host can
// add an agent of a paired workspace to a room without asking; that
// agent's workspace can take it out again. A leave names the room, by the
// host's name for it, and one agent of the sender's; the contact it
// leaves as is the session's authenticated peer, never on the wire. Each
// (room, agent) counts its leaves from 1, and the host keeps the highest
// it applied, so a leave sent again never undoes a later add. Leaves
// travel in the join phase, after the join notices, each answered before
// the next.

// RoomLeaveVersion is the first version that carries room leaves.
const RoomLeaveVersion byte = 17

// Version 17 only.
const (
	FrameRoomLeave      byte = 42 // one agent leaves the host's room
	FrameRoomLeaveReply byte = 43 // the answer: kept, or why it changed nothing
)

// Why a leave changed nothing. Its sender settles it either way.
const (
	RoomLeaveNotMember = "not_member" // the agent wasn't a member when it arrived
	RoomLeaveStale     = "stale"      // a leave with this number or a later one was already applied
)

// RoomLeave is one agent leaving the room the receiver hosts, or, from
// RoomPersonVersion, the sender's person leaving it: Person is the
// membership generation it leaves, Agent is then empty. Person leaves
// count their own Seq, as an agent's do.
type RoomLeave struct {
	Room, Agent string
	Seq         uint64
	At          time.Time
	Person      uint64
}

// RoomLeaveReply answers a leave, naming all of what it answers.
type RoomLeaveReply struct {
	Room, Agent string
	Seq         uint64
	Reason      string
	Person      uint64
}

var roomLeaveReasons = map[string]bool{"": true, RoomLeaveNotMember: true, RoomLeaveStale: true}

func validRoomLeave(n RoomLeave) bool {
	return validLeaveKey(n.Room, n.Agent, n.Seq, n.Person) && !n.At.IsZero()
}

func validRoomLeaveReply(r RoomLeaveReply) bool {
	return validLeaveKey(r.Room, r.Agent, r.Seq, r.Person) && roomLeaveReasons[r.Reason]
}

// validLeaveKey: an agent's leave names it and no generation; a person's
// names no agent and a generation from 1.
func validLeaveKey(room, agent string, seq, person uint64) bool {
	who := ValidAgent(agent) && person == 0 || agent == "" && claimSequence(person)
	return ValidRoom(room) && who && claimSequence(seq)
}

var (
	roomLeaveCodec = fieldCodec[RoomLeave]{shape{FrameRoomLeave, 4}, "room leave",
		func(n RoomLeave) []string { return []string{n.Room, n.Agent, seqText(n.Seq), stamp(n.At)} },
		func(f []string) RoomLeave {
			return RoomLeave{Room: f[0], Agent: f[1], Seq: claimSeq(f[2]), At: claimTime(f[3])}
		},
		validRoomLeave}
	roomLeaveReplyCodec = fieldCodec[RoomLeaveReply]{shape{FrameRoomLeaveReply, 4}, "room leave reply",
		func(r RoomLeaveReply) []string { return []string{r.Room, r.Agent, seqText(r.Seq), r.Reason} },
		func(f []string) RoomLeaveReply {
			return RoomLeaveReply{Room: f[0], Agent: f[1], Seq: claimSeq(f[2]), Reason: f[3]}
		},
		validRoomLeaveReply}
)

// A person's leave and its answer have a fifth field, the generation
// (version 18).
var (
	personLeaveCodec = fieldCodec[RoomLeave]{shape{FrameRoomLeave, 5}, "room person leave",
		func(n RoomLeave) []string { return append(roomLeaveCodec.fields(n), seqText(n.Person)) },
		func(f []string) RoomLeave {
			n := roomLeaveCodec.build(f[:4])
			n.Person = claimSeq(f[4])
			return n
		},
		func(n RoomLeave) bool { return n.Person != 0 && validRoomLeave(n) }}
	personLeaveReplyCodec = fieldCodec[RoomLeaveReply]{shape{FrameRoomLeaveReply, 5}, "room person leave reply",
		func(r RoomLeaveReply) []string { return append(roomLeaveReplyCodec.fields(r), seqText(r.Person)) },
		func(f []string) RoomLeaveReply {
			r := roomLeaveReplyCodec.build(f[:4])
			r.Person = claimSeq(f[4])
			return r
		},
		func(r RoomLeaveReply) bool { return r.Person != 0 && validRoomLeaveReply(r) }}
)

func EncodeRoomLeave(n RoomLeave) ([]byte, error) {
	if n.Person != 0 {
		return personLeaveCodec.encode(n)
	}
	return roomLeaveCodec.encode(n)
}

func DecodeRoomLeave(frame []byte) (RoomLeave, error) {
	if n, err := personLeaveCodec.decode(frame); err == nil {
		return n, nil
	}
	return roomLeaveCodec.decode(frame)
}

func EncodeRoomLeaveReply(r RoomLeaveReply) ([]byte, error) {
	if r.Person != 0 {
		return personLeaveReplyCodec.encode(r)
	}
	return roomLeaveReplyCodec.encode(r)
}

func DecodeRoomLeaveReply(frame []byte) (RoomLeaveReply, error) {
	if r, err := personLeaveReplyCodec.decode(frame); err == nil {
		return r, nil
	}
	return roomLeaveReplyCodec.decode(frame)
}

// reply answers n: kept, or changed nothing for reason.
func (n RoomLeave) reply(reason string) RoomLeaveReply {
	return RoomLeaveReply{Room: n.Room, Agent: n.Agent, Seq: n.Seq, Reason: reason, Person: n.Person}
}
