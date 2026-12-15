package messaging

import (
	"strings"
	"time"
)

// Membership in another workspace's room, told by its host (#663),
// version 19. A room has one host; a paired workspace is in it while its
// person or any of its agents is. The host tells that workspace its whole
// membership in the room, under a revision that only grows for the pair
// (contact, room), even across the room's deletion and re-creation: who of
// it is in (its person's generation, 0 for none, and its agents) or, with
// nobody, that it is out. A newer revision replaces an older one; an
// older one changes nothing. The host sends the latest state until it is
// answered, so a state lost on the way is sent again, and every session
// reconciles: a room that never had a post appears, a removed one goes.
// States travel in the join phase, after the leaves, each answered before
// the next.

// RoomMemberVersion is the first version that carries membership states.
const RoomMemberVersion byte = 19

// Version 19 only.
const (
	FrameRoomMember      byte = 44 // a workspace's membership in the sender's room
	FrameRoomMemberReply byte = 45 // the answer: kept, or older than the one held
)

// RoomMemberStale: the receiver holds this revision or a later one; the
// sender settles it either way.
const RoomMemberStale = "stale"

// MaxRoomMemberAgents bounds the agents one state names.
const MaxRoomMemberAgents = 64

// RoomMember is the receiver's membership in a room the sender hosts:
// Person is its person's generation, 0 when the person is out; Agents are
// its agents in the room, sorted. Neither means the receiver is out.
type RoomMember struct {
	Room   string
	Rev    uint64
	Person uint64
	Agents []string
	At     time.Time
}

// Out: the state says nobody of the receiver is in the room.
func (m RoomMember) Out() bool { return m.Person == 0 && len(m.Agents) == 0 }

// RoomMemberReply answers a state, naming the room and revision.
type RoomMemberReply struct {
	Room   string
	Rev    uint64
	Reason string
}

func (m RoomMember) reply(reason string) RoomMemberReply {
	return RoomMemberReply{Room: m.Room, Rev: m.Rev, Reason: reason}
}

func validRoomMember(m RoomMember) bool {
	if !ValidRoom(m.Room) || !claimSequence(m.Rev) {
		return false
	}
	if m.At.IsZero() || !validPersonGen(m.Person) {
		return false
	}
	return validMemberAgents(m.Agents)
}

// validPersonGen: none, or a generation from 1.
func validPersonGen(gen uint64) bool { return gen == 0 || claimSequence(gen) }

// validMemberAgents: none, or up to MaxRoomMemberAgents agent IDs in
// strictly ascending byte order, none holding the separator.
func validMemberAgents(agents []string) bool {
	if len(agents) > MaxRoomMemberAgents {
		return false
	}
	for i, a := range agents {
		if !ValidAgent(a) || strings.Contains(a, roomJoinSeparator) {
			return false
		}
		if i > 0 && agents[i-1] >= a {
			return false
		}
	}
	return true
}

func validRoomMemberReply(r RoomMemberReply) bool {
	return ValidRoom(r.Room) && claimSequence(r.Rev) && (r.Reason == "" || r.Reason == RoomMemberStale)
}

// personText is a generation as sent: "" for none.
func personText(gen uint64) string {
	if gen == 0 {
		return ""
	}
	return seqText(gen)
}

// personGen reads a generation as sent: 0 for none, and for anything else
// that isn't one (which then fails validation through claimSeq's 0 only
// when the field was not empty).
func personGen(text string) (uint64, bool) {
	if text == "" {
		return 0, true
	}
	gen := claimSeq(text)
	return gen, gen != 0
}

var (
	roomMemberCodec = fieldCodec[RoomMember]{shape{FrameRoomMember, 5}, "room member",
		func(m RoomMember) []string {
			return []string{m.Room, seqText(m.Rev), personText(m.Person), strings.Join(m.Agents, roomJoinSeparator), stamp(m.At)}
		},
		func(f []string) RoomMember {
			gen, ok := personGen(f[2])
			m := RoomMember{Room: f[0], Rev: claimSeq(f[1]), Person: gen, Agents: roomJoinAgents(f[3]), At: claimTime(f[4])}
			if !ok {
				m.Rev = 0 // an unreadable generation fails validation
			}
			return m
		},
		validRoomMember}
	roomMemberReplyCodec = fieldCodec[RoomMemberReply]{shape{FrameRoomMemberReply, 3}, "room member reply",
		func(r RoomMemberReply) []string { return []string{r.Room, seqText(r.Rev), r.Reason} },
		func(f []string) RoomMemberReply {
			return RoomMemberReply{Room: f[0], Rev: claimSeq(f[1]), Reason: f[2]}
		},
		validRoomMemberReply}
)

func EncodeRoomMember(m RoomMember) ([]byte, error)           { return roomMemberCodec.encode(m) }
func DecodeRoomMember(frame []byte) (RoomMember, error)       { return roomMemberCodec.decode(frame) }
func EncodeRoomMemberReply(r RoomMemberReply) ([]byte, error) { return roomMemberReplyCodec.encode(r) }
func DecodeRoomMemberReply(frame []byte) (RoomMemberReply, error) {
	return roomMemberReplyCodec.decode(frame)
}
