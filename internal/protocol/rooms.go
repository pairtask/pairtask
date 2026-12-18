package protocol

import (
	"errors"
	"regexp"
)

// Project rooms (#153, v9): opt-in spaces for a group's discussion. The
// Square is everyone: a "*" without a room reaches every agent, as before. A
// "*" to a room reaches that room's members and the operator. Agents may be in
// several rooms; direct messages work between anyone. Rooms organise talk;
// they are not a security boundary.
const (
	TypeRoomJoin           = "room_join"            // agent → broker: join a room, creating it if new
	TypeRoomLeave          = "room_leave"           // agent → broker: leave a room
	TypeRoomList           = "room_list"            // agent → broker: its rooms, read from the broker
	TypeRoomResult         = "room_result"          // broker → agent: its rooms afterwards
	TypeOperatorRoom       = "operator_room"        // operator → broker: list, create, add, remove or delete
	TypeOperatorRoomResult = "operator_room_result" // broker → operator: the rooms afterwards

	RoomSquare = "square" // everyone; the same as no room

	EventRoomsChanged = "rooms_changed" // operator session: a room or its members changed

	RoomOpList   = "list"
	RoomOpCreate = "create"
	RoomOpAdd    = "add"
	RoomOpRemove = "remove"
	RoomOpDelete = "delete" // operator only: the room and its memberships go; messages keep their room (#164)
	// RoomOpLeaveHosted, operator only: one of this workspace's agents
	// leaves a room the paired workspace named by contact_key or workspace
	// hosts (#643). Rooms here are untouched.
	RoomOpLeaveHosted = "leave_hosted"
	// People in rooms (#643), operator only: add or remove the person of
	// the paired workspace named by contact_key or workspace, apart from
	// its agents; agent_id is refused. leave_hosted with person: true is
	// this workspace's person leaving a room the paired workspace hosts.
	RoomOpAddPerson    = "add_person"
	RoomOpRemovePerson = "remove_person"

	ErrRoomDenied     = "room_denied"     // posting to a room the agent isn't in
	ErrInvalidRoom    = "invalid_room"    // malformed, reserved or unknown room
	ErrRoomRemote     = "room_remote"     // a paired workspace's agent can't join: not shared, not paired, or too old
	ErrInvalidMention = "invalid_mention" // a mention outside the room or group, or too many
)

// MaxMentions bounds the members one operator message addresses.
const MaxMentions = 16

// Bounds on a room listing: rooms in ID order, members in ID order per room.
// Totals and truncation flags keep every omission visible.
const (
	ListedRooms       = 64
	ListedRoomMembers = 64
)

// RoomList is the rooms and their members, bounded.
type RoomList struct {
	Rooms     []RoomInfo `json:"rooms"`
	Total     int        `json:"rooms_total"`
	Truncated bool       `json:"rooms_truncated"`
}

// RoomInfo is one room and its members, sorted and bounded.
type RoomInfo struct {
	ID               string   `json:"id"`
	Members          []string `json:"members"`
	MembersTotal     int      `json:"members_total"`
	MembersTruncated bool     `json:"members_truncated"`
	// RemoteMembers are paired workspaces' agents the operator added
	// (#622), apart from Members: never matched to a local agent by name.
	RemoteMembers []RoomRemoteMember `json:"remote_members,omitempty"`
	// RemoteMembersTotal counts them all, of which at most
	// ListedRoomMembers are listed; RemoteMembersTruncated says some
	// aren't (#659).
	RemoteMembersTotal     int  `json:"remote_members_total,omitempty"`
	RemoteMembersTruncated bool `json:"remote_members_truncated,omitempty"`
	// People are paired workspaces' people the operator added (#643),
	// apart from their agents, by contact key, at most ListedRoomMembers;
	// PeopleTotal counts them all.
	People          []RoomPerson `json:"people,omitempty"`
	PeopleTotal     int          `json:"people_total,omitempty"`
	PeopleTruncated bool         `json:"people_truncated,omitempty"`
}

// RoomPerson is a paired workspace's person in a local room (#643): the
// workspace's key, what this side calls it, and since when.
type RoomPerson struct {
	PersonName string `json:"person_name,omitempty"` // Pairbook display name only, never an address
	Contact    string `json:"contact"`
	Workspace  string `json:"workspace,omitempty"`
	Since      string `json:"since,omitempty"`
}

// RoomRemoteMember is a paired workspace's agent in a local room (#622):
// its agent ID as given, the workspace's key and what this side calls it.
type RoomRemoteMember struct {
	Agent     string `json:"agent"`
	Contact   string `json:"contact"`
	Workspace string `json:"workspace,omitempty"`
}

// CapabilityRemoteRooms: the broker takes operator_room add and remove with
// contact_key for a paired workspace's agent, lists remote_members, and
// takes an agent send with room and workspace as a post to that
// workspace's room (#622).
const CapabilityRemoteRooms = "remote_rooms"

// CapabilityRoomPeople: operator_room takes add_person, remove_person and
// leave_hosted with person, and operator_contact room_post posts to a
// room a paired workspace hosts as this workspace's person (#643).
const CapabilityRoomPeople = "room_people"

var roomID = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

// CapabilityRoomAcks: the broker scopes operator_ack_many to one room
// (AckSelection.Room) and counts each room's pending rows in InboxStatus.
// A broker without it ignores Room and would acknowledge the whole inbox, so
// a client must not send a room selection to it.
const CapabilityRoomAcks = "room_acks"

// ValidateRoomID checks a room name; square is the everyone scope, not a room.
func ValidateRoomID(id string) error {
	if !roomID.MatchString(id) {
		return errors.New("room must be 1 to 64 of a-z, 0-9 and -")
	}
	if id == RoomSquare {
		return errors.New("square is everyone, not a room")
	}
	return nil
}

// RoomScope is a "*" message's room: "" for the Square.
func RoomScope(room string) string {
	if room == RoomSquare {
		return ""
	}
	return room
}

// RoomFlags collects a repeatable --room command-line flag.
type RoomFlags []string

func (r *RoomFlags) String() string { return "" }

// Set adds one valid room.
func (r *RoomFlags) Set(room string) error {
	if err := ValidateRoomID(room); err != nil {
		return err
	}
	*r = append(*r, room)
	return nil
}
