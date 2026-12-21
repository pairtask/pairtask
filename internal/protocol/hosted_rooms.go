package protocol

import "errors"

// RoomOpHostedRooms lists this workspace's known memberships at one host.
const RoomOpHostedRooms = "hosted_rooms"

// HostedRoomList is a local snapshot for one current pairing, never a
// new grant. The host checks membership again on each post.
type HostedRoomList struct {
	Contact   string       `json:"contact"`
	Pairing   int64        `json:"pairing"`
	Rooms     []HostedRoom `json:"rooms"`
	Total     int          `json:"total"`
	Truncated bool         `json:"truncated"`
	// Rooms and its total still refer only to the person's memberships.
	// Older clients use each Rooms entry to offer Post and Leave. Never
	// put a room there just because an agent belongs to it (#713).
	AgentRooms          []HostedRoomAgents `json:"agent_rooms,omitempty"`
	AgentRoomsTotal     int                `json:"agent_rooms_total,omitempty"`
	AgentRoomsTruncated bool               `json:"agent_rooms_truncated,omitempty"`
}

// HostedRoomAgents names only the agents of this workspace that the host
// lists in its room. A room can also be present in Rooms for the person.
type HostedRoomAgents struct {
	Room   string   `json:"room"`
	Agents []string `json:"agents"`
}

// HostedRoom is a room from which a copy came for this person. Gen is
// the membership that a leave applies to, Since the first copy's time.
type HostedRoom struct {
	Room  string `json:"room"`
	Gen   uint64 `json:"gen"`
	Since string `json:"since"`
}

// ValidateHostedRooms requires a full key. A display name may be shared.
func ValidateHostedRooms(m Message) error {
	if m.Room != "" || m.AgentID != "" {
		return errors.New("hosted_rooms does not take a room or agent_id")
	}
	if m.RoomPerson || m.Workspace != "" {
		return errors.New("hosted_rooms takes only contact_key")
	}
	if m.ContactEpoch != 0 {
		return errors.New("hosted_rooms always uses the current pairing")
	}
	return validContactKey(m.ContactKey)
}

// AgentHostedRoom is a room a paired workspace hosts that an agent here
// is in, as that workspace told this side (#663): the host by its full key
// and this side's name for it. Post there with send's workspace and room.
type AgentHostedRoom struct {
	Room      string `json:"room"`
	Workspace string `json:"workspace"`
	Label     string `json:"label,omitempty"`
}
