package protocol

import (
	"errors"
	"time"
)

// RoomOpWaiting lists the rooms that wait for this workspace's person: a
// post tags them, or they were added to a paired workspace's room and
// haven't seen it. RoomOpSeen says they saw one, with seq the through its
// entry had, room_gen its gen and contact_epoch its pairing: a tag or an
// addition that came after it goes on waiting.
const (
	RoomOpWaiting = "waiting"
	RoomOpSeen    = "seen"
)

// CapabilityRoomsWaiting: the broker answers RoomOpWaiting and RoomOpSeen.
const CapabilityRoomsWaiting = "rooms_waiting"

// WaitingTaggers bounds the names one waiting room carries.
const WaitingTaggers = 8

// RoomsWaiting are the rooms that wait, those with a tag first, the oldest
// tag first of all, then the newest addition. It never carries what a post
// says.
type RoomsWaiting struct {
	Rooms     []RoomWaiting `json:"rooms"`
	Total     int           `json:"total"`
	Truncated bool          `json:"truncated"`
}

// RoomWaiting is one room that waits. Contact is the paired workspace that
// hosts it, "" for a room here.
type RoomWaiting struct {
	Contact string `json:"contact,omitempty"`
	Room    string `json:"room"`
	// Tags counts the posts that tag the person and wait, until
	// acknowledged or seen. By is who wrote them, newest first, at most
	// WaitingTaggers.
	Tags  int          `json:"tags,omitempty"`
	By    []RoomTagger `json:"by,omitempty"`
	Since *time.Time   `json:"since,omitempty"` // the oldest of them
	// Through is the newest of them, by sequence here, for RoomOpSeen, and
	// ThroughID its message ID as the room's host knows it: what tells a
	// reader whether it has that post in front of it.
	Through   uint64 `json:"through,omitempty"`
	ThroughID string `json:"through_id,omitempty"`
	// AddedAt is when the person was added, as this workspace learned it;
	// unset once they saw it.
	AddedAt *time.Time `json:"added_at,omitempty"`
	// Gen and Pairing are the membership AddedAt is of, for RoomOpSeen.
	Gen     uint64 `json:"gen,omitempty"`
	Pairing int64  `json:"pairing,omitempty"`
}

// RoomTagger is who tagged: an agent, or "" for a workspace's person, and
// the paired workspace they belong to, "" for this one.
type RoomTagger struct {
	Agent   string `json:"agent,omitempty"`
	Contact string `json:"contact,omitempty"`
}

// ValidateRoomsWaiting: the list takes nothing; what is seen is one room,
// here or, with contact_key, a paired workspace's.
func ValidateRoomsWaiting(m Message) error {
	switch {
	case m.AgentID != "", m.Workspace != "", m.RoomPerson:
		return errors.New(m.RoomOp + " takes no agent or workspace name")
	case m.RoomOp == RoomOpSeen:
		return ValidateRoomID(m.Room)
	case namesRoom(m), m.Seq != 0:
		return errors.New("waiting lists every room")
	default:
		return nil
	}
}

// namesRoom: m names a room or one membership of it.
func namesRoom(m Message) bool {
	return m.Room != "" || m.ContactKey != "" || m.RoomGen != 0 || m.ContactEpoch != 0
}
