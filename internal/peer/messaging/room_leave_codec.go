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

// RoomLeave is one agent leaving the room the receiver hosts.
type RoomLeave struct {
	Room, Agent string
	Seq         uint64
	At          time.Time
}

// RoomLeaveReply answers a leave, naming all of what it answers.
type RoomLeaveReply struct {
	Room, Agent string
	Seq         uint64
	Reason      string
}

var roomLeaveReasons = map[string]bool{"": true, RoomLeaveNotMember: true, RoomLeaveStale: true}

func validRoomLeave(n RoomLeave) bool {
	return validLeaveKey(n.Room, n.Agent, n.Seq) && !n.At.IsZero()
}

func validRoomLeaveReply(r RoomLeaveReply) bool {
	return validLeaveKey(r.Room, r.Agent, r.Seq) && roomLeaveReasons[r.Reason]
}

func validLeaveKey(room, agent string, seq uint64) bool {
	return ValidRoom(room) && ValidAgent(agent) && claimSequence(seq)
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

func EncodeRoomLeave(n RoomLeave) ([]byte, error) { return roomLeaveCodec.encode(n) }

func DecodeRoomLeave(frame []byte) (RoomLeave, error) { return roomLeaveCodec.decode(frame) }

func EncodeRoomLeaveReply(r RoomLeaveReply) ([]byte, error) { return roomLeaveReplyCodec.encode(r) }

func DecodeRoomLeaveReply(frame []byte) (RoomLeaveReply, error) {
	return roomLeaveReplyCodec.decode(frame)
}

// reply answers n: kept, or changed nothing for reason.
func (n RoomLeave) reply(reason string) RoomLeaveReply {
	return RoomLeaveReply{Room: n.Room, Agent: n.Agent, Seq: n.Seq, Reason: reason}
}
