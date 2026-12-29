package messaging

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// Who has which part of a message in another workspace's room, told by its
// host, version 25. A room's host records every member's claims, its own
// agents' and the notices of each guest, and the first it recorded has a
// part. It tells each guest workspace the whole state of a message under a
// revision that only grows for the pair (contact, message). A newer
// revision replaces an older one; the host sends the latest until it is
// answered, so a state lost on the way is sent again. Nobody's claim ends
// by it: one that came second stays, marked, and has the part once the
// first lets go. States travel in the join phase, after the memberships,
// each answered before the next.

// RoomClaimsVersion is the first version that carries claim states.
const RoomClaimsVersion byte = 25

// Version 25 only.
const (
	FrameRoomClaims      byte = 51 // the claims on a message in the sender's room
	FrameRoomClaimsReply byte = 52 // the answer: kept, or older than the one held
)

// RoomClaimsStale: the receiver holds this revision or a later one; the
// sender settles it either way.
const RoomClaimsStale = "stale"

const (
	// MaxRoomClaims bounds the claims one state names.
	MaxRoomClaims = 16
	// ClaimTopicBytes bounds a topic, ClaimLabelBytes a workspace's name.
	ClaimTopicBytes = 120
	ClaimLabelBytes = 256
	// maxHiddenClaims bounds the number of hidden parts.
	maxHiddenClaims = 9999
)

// RoomClaims is where the claims on Message, in the sender's room Room,
// stand. Message names it as the receiver does. Hidden counts the parts
// held by agents the receiver may not see, whose tasks aren't told either.
type RoomClaims struct {
	Room    string
	Message ReplyRef
	Rev     uint64
	Claims  []RoomClaim
	Hidden  int
	At      time.Time
}

// RoomClaim is one claim that holds its part or came second to it. Agent
// is "" for a holder the receiver may not see, told only for a task it
// knows: the reply, or one it claimed; the workspace and topic are then
// left out too. Workspace is the claimant's key, "" for the sender's
// own agent. Seq is, for the receiver's own claim, the sequence number of
// the notice it reflects, else 0.
type RoomClaim struct {
	Task      string `json:"task"`
	Role      string `json:"role"`
	State     string `json:"state"`
	Agent     string `json:"agent,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Label     string `json:"label,omitempty"`
	Topic     string `json:"topic,omitempty"`
	Seq       uint64 `json:"seq,omitempty"`
	Second    bool   `json:"second,omitempty"`
}

// RoomClaimsReply answers a state, naming the message and revision.
type RoomClaimsReply struct {
	Message ReplyRef
	Rev     uint64
	Reason  string
}

func (c RoomClaims) reply(reason string) RoomClaimsReply {
	return RoomClaimsReply{Message: c.Message, Rev: c.Rev, Reason: reason}
}

// claimedRef: a message named by its sender or by its receiver.
func claimedRef(r ReplyRef) bool {
	return ValidID(r.ID) && (r.Author == ReplyBySender || r.Author == ReplyByReceiver)
}

func validRoomClaims(c RoomClaims) bool {
	if !ValidRoom(c.Room) || !claimedRef(c.Message) {
		return false
	}
	if !claimSequence(c.Rev) || c.At.IsZero() {
		return false
	}
	if c.Hidden < 0 || c.Hidden > maxHiddenClaims {
		return false
	}
	return validClaimList(c.Claims)
}

// validClaimList: up to MaxRoomClaims valid claims, one holder per part.
func validClaimList(claims []RoomClaim) bool {
	if len(claims) > MaxRoomClaims {
		return false
	}
	held := map[[2]string]bool{}
	for _, c := range claims {
		part := [2]string{c.Task, c.Role}
		if !c.valid() || !c.Second && held[part] {
			return false
		}
		held[part] = held[part] || !c.Second
	}
	return true
}

func (c RoomClaim) valid() bool {
	if !claimTask.MatchString(c.Task) || !claimRoles[c.Role] {
		return false
	}
	if c.State != ClaimActive && c.State != ClaimDone {
		return false // a released claim holds nothing and isn't told
	}
	return c.validClaimant() && c.Seq <= maxClaimSequence
}

// validClaimant: an agent with bounded words about it, or none at all.
func (c RoomClaim) validClaimant() bool {
	if c.Agent == "" {
		return c == RoomClaim{Task: c.Task, Role: c.Role, State: c.State, Second: c.Second}
	}
	if !ValidAgent(c.Agent) || len(c.Workspace) > ClaimLabelBytes {
		return false
	}
	return claimWords(c.Topic, ClaimTopicBytes) && claimWords(c.Label, ClaimLabelBytes)
}

// claimWords: one bounded line.
func claimWords(text string, max int) bool {
	return len(text) <= max && !strings.ContainsAny(text, "\n\r")
}

func validRoomClaimsReply(r RoomClaimsReply) bool {
	return claimedRef(r.Message) && claimSequence(r.Rev) && (r.Reason == "" || r.Reason == RoomClaimsStale)
}

// claimList is the claims as sent.
func claimList(claims []RoomClaim) string {
	if len(claims) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(claims) // strings and numbers always encode
	return string(b)
}

// readClaimList reads claims as sent; ok is false for anything that isn't
// exactly what claimList writes.
func readClaimList(text string) (claims []RoomClaim, ok bool) {
	if json.Unmarshal([]byte(text), &claims) != nil {
		return nil, false
	}
	return claims, claimList(claims) == text
}

// hiddenCount reads a count as sent; -1, never valid, for anything else.
func hiddenCount(text string) int {
	n, err := strconv.Atoi(text)
	if err != nil || strconv.Itoa(n) != text {
		return -1
	}
	return n
}

var (
	roomClaimsCodec = fieldCodec[RoomClaims]{shape{FrameRoomClaims, 7}, "room claims",
		func(c RoomClaims) []string {
			return []string{c.Room, c.Message.ID, sideText(c.Message.Author), seqText(c.Rev), claimList(c.Claims), strconv.Itoa(c.Hidden), stamp(c.At)}
		},
		func(f []string) RoomClaims {
			c := RoomClaims{Room: f[0], Message: ReplyRef{ID: f[1], Author: roomJoinSide(f[2])}, Rev: claimSeq(f[3]), Hidden: hiddenCount(f[5]), At: claimTime(f[6])}
			var ok bool
			if c.Claims, ok = readClaimList(f[4]); !ok {
				c.Rev = 0 // unreadable claims fail validation
			}
			return c
		},
		validRoomClaims}
	roomClaimsReplyCodec = fieldCodec[RoomClaimsReply]{shape{FrameRoomClaimsReply, 4}, "room claims reply",
		func(r RoomClaimsReply) []string {
			return []string{r.Message.ID, sideText(r.Message.Author), seqText(r.Rev), r.Reason}
		},
		func(f []string) RoomClaimsReply {
			return RoomClaimsReply{Message: ReplyRef{ID: f[0], Author: roomJoinSide(f[1])}, Rev: claimSeq(f[2]), Reason: f[3]}
		},
		validRoomClaimsReply}
)

func EncodeRoomClaims(c RoomClaims) ([]byte, error)           { return roomClaimsCodec.encode(c) }
func DecodeRoomClaims(frame []byte) (RoomClaims, error)       { return roomClaimsCodec.decode(frame) }
func EncodeRoomClaimsReply(r RoomClaimsReply) ([]byte, error) { return roomClaimsReplyCodec.encode(r) }
func DecodeRoomClaimsReply(frame []byte) (RoomClaimsReply, error) {
	return roomClaimsReplyCodec.decode(frame)
}
