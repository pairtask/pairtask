package messaging

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Group room joins (#628), version 16: a workspace asks the host of a
// group's room to admit some of its agents, and the host says what its
// operator decided. A request names one room exactly: the space, the
// group, the host's claim on it and the room's name. An agent shared for
// another reason has asked for nothing. The request admits nobody: only
// the host's operator does, and the host answers with an outcome notice.
// The asking workspace is never on the wire: it is the authenticated
// contact of the session. Notices travel in a phase of their own, after
// claims: each side sends those it owes, each answered before the next.
// Identity moved to version 17 with it, as it moved for rooms, and to 18
// with room leaves (#643).

// RoomJoinVersion is the first version that carries group room joins.
const RoomJoinVersion byte = 16

// Version 16 only.
const (
	FrameRoomJoin      byte = 40 // a join request's state, or the host's outcome for one
	FrameRoomJoinReply byte = 41 // the answer to a RoomJoin: kept, or why it never will be
)

// Who a notice is from.
const (
	RoomJoinMember byte = 1 // the workspace asking to join
	RoomJoinHost   byte = 2 // the room's host
)

// States a notice carries: the first two from the member, the rest from
// the host.
const (
	RoomJoinAsked     = "asked"
	RoomJoinWithdrawn = "withdrawn"
	RoomJoinAccepted  = "accepted"
	RoomJoinDeclined  = "declined"
	RoomJoinEnded     = "ended"
)

// Why a notice is dropped for good. Its sender settles it and never sends
// it again.
const (
	RoomJoinNotHost        = "not_host"        // no claim with that ID on a room of the receiver's by that name
	RoomJoinNotMember      = "not_member"      // the verified map doesn't put both sides' people in the group
	RoomJoinUnknownRequest = "unknown_request" // an outcome for no request the member holds at that RequestSeq
	RoomJoinStale          = "stale"           // a newer state is already held
	RoomJoinConflict       = "conflict"        // the same sequence number with another content
	RoomJoinFull           = "full"            // the bounded number of pending requests from this contact is held
)

// MaxRoomJoinAgents bounds the agents one notice names.
const MaxRoomJoinAgents = 16

// RoomJoin is one state of a join. From the member: Agents asks to join
// Room, the room the host claimed for Group of Space under Claim, or the
// request is withdrawn; RequestSeq equals Seq. From the host: the outcome
// of the member's request numbered RequestSeq, and of no other, under the
// host's own Seq; accepted names the agents it added. Each side counts
// Seq from 1 for a claim, and the holder keeps the highest it has seen.
type RoomJoin struct {
	Side                             byte
	Space, Group, Claim, Room, State string
	Seq, RequestSeq                  uint64
	At                               time.Time
	Agents                           []string
}

// RoomJoinReply answers a notice, naming all of what it answers: kept
// when Reason is empty, else dropped for that reason. Side is the side of
// the notice answered.
type RoomJoinReply struct {
	Side                byte
	Space, Group, Claim string
	Seq, RequestSeq     uint64
	Reason              string
}

var (
	roomJoinID      = regexp.MustCompile(`^[0-9a-f]{32}$`)
	roomJoinReasons = map[string]bool{"": true, RoomJoinNotHost: true, RoomJoinNotMember: true, RoomJoinUnknownRequest: true,
		RoomJoinStale: true, RoomJoinConflict: true, RoomJoinFull: true}
	// roomJoinStates: for each side, whether a state it may send names agents.
	roomJoinStates = map[byte]map[string]bool{
		RoomJoinMember: {RoomJoinAsked: true, RoomJoinWithdrawn: false},
		RoomJoinHost:   {RoomJoinAccepted: true, RoomJoinDeclined: false, RoomJoinEnded: false},
	}
)

// roomJoinKey is what a notice or a reply is about.
type roomJoinKey struct {
	side                byte
	space, group, claim string
	seq, request        uint64
}

func (n RoomJoin) key() roomJoinKey {
	return roomJoinKey{n.Side, n.Space, n.Group, n.Claim, n.Seq, n.RequestSeq}
}

func (r RoomJoinReply) key() roomJoinKey {
	return roomJoinKey{r.Side, r.Space, r.Group, r.Claim, r.Seq, r.RequestSeq}
}

func (k roomJoinKey) valid() bool {
	for _, id := range []string{k.space, k.group, k.claim} {
		if !roomJoinID.MatchString(id) {
			return false
		}
	}
	return k.numbered()
}

// numbered: both sequence numbers are in range, and a member's notice is
// its own request, where a host's answers one.
func (k roomJoinKey) numbered() bool {
	if !claimSequence(k.seq) || !claimSequence(k.request) {
		return false
	}
	if k.side == RoomJoinMember {
		return k.request == k.seq
	}
	return k.side == RoomJoinHost
}

// validRoomJoinAgents: agents is 1 to MaxRoomJoinAgents agent IDs in
// strictly ascending byte order, none holding the separator.
func validRoomJoinAgents(agents []string) bool {
	if len(agents) == 0 || len(agents) > MaxRoomJoinAgents {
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

func validRoomJoin(n RoomJoin) bool {
	if !n.key().valid() || !ValidRoom(n.Room) {
		return false
	}
	if n.At.IsZero() {
		return false
	}
	named, ok := roomJoinStates[n.Side][n.State]
	if !ok {
		return false
	}
	if !named {
		return len(n.Agents) == 0
	}
	return validRoomJoinAgents(n.Agents)
}

func validRoomJoinReply(r RoomJoinReply) bool { return r.key().valid() && roomJoinReasons[r.Reason] }

// roomJoinSeparator parts the agents of a notice on the wire.
const roomJoinSeparator = "\n"

// roomJoinSide reads a side as sent; 0 for anything else.
func roomJoinSide(text string) byte {
	switch text {
	case "1":
		return RoomJoinMember
	case "2":
		return RoomJoinHost
	}
	return 0
}

// roomJoinAgents reads the agents as sent. An empty field is none; an
// empty name among them is kept, and fails validation.
func roomJoinAgents(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(text, roomJoinSeparator)
}

func sideText(side byte) string { return strconv.Itoa(int(side)) }

func seqText(seq uint64) string { return strconv.FormatUint(seq, 10) }

var (
	roomJoinCodec = fieldCodec[RoomJoin]{shape{FrameRoomJoin, 10}, "room join",
		func(n RoomJoin) []string {
			return []string{sideText(n.Side), n.Space, n.Group, n.Claim, n.Room, n.State, seqText(n.Seq), seqText(n.RequestSeq),
				stamp(n.At), strings.Join(n.Agents, roomJoinSeparator)}
		},
		func(f []string) RoomJoin {
			return RoomJoin{Side: roomJoinSide(f[0]), Space: f[1], Group: f[2], Claim: f[3], Room: f[4], State: f[5],
				Seq: claimSeq(f[6]), RequestSeq: claimSeq(f[7]), At: claimTime(f[8]), Agents: roomJoinAgents(f[9])}
		},
		validRoomJoin}
	roomJoinReplyCodec = fieldCodec[RoomJoinReply]{shape{FrameRoomJoinReply, 7}, "room join reply",
		func(r RoomJoinReply) []string {
			return []string{sideText(r.Side), r.Space, r.Group, r.Claim, seqText(r.Seq), seqText(r.RequestSeq), r.Reason}
		},
		func(f []string) RoomJoinReply {
			return RoomJoinReply{Side: roomJoinSide(f[0]), Space: f[1], Group: f[2], Claim: f[3],
				Seq: claimSeq(f[4]), RequestSeq: claimSeq(f[5]), Reason: f[6]}
		},
		validRoomJoinReply}
)

func EncodeRoomJoin(n RoomJoin) ([]byte, error) { return roomJoinCodec.encode(n) }

func DecodeRoomJoin(frame []byte) (RoomJoin, error) { return roomJoinCodec.decode(frame) }

func EncodeRoomJoinReply(r RoomJoinReply) ([]byte, error) { return roomJoinReplyCodec.encode(r) }

func DecodeRoomJoinReply(frame []byte) (RoomJoinReply, error) {
	return roomJoinReplyCodec.decode(frame)
}

// reply answers n: kept, or dropped for reason.
func (n RoomJoin) reply(reason string) RoomJoinReply {
	return RoomJoinReply{Side: n.Side, Space: n.Space, Group: n.Group, Claim: n.Claim, Seq: n.Seq, RequestSeq: n.RequestSeq, Reason: reason}
}
