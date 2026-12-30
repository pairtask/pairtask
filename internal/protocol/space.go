package protocol

import (
	"encoding/json"
	"time"
)

// Pairbook spaces (operator → broker): create or join a space in a Pairbook
// directory, approve members, publish this workspace's address. The broker
// signs with the workspace key and keeps a pin per space.
const (
	TypeOperatorSpace       = "operator_space"        // operator → broker, operator-only
	TypeOperatorSpaceResult = "operator_space_result" // broker → operator

	SpaceOpList     = "list"
	SpaceOpCreate   = "create"   // directory, optional id and name
	SpaceOpInvite   = "invite"   // space, optional valid_for_ms (default 24h)
	SpaceOpJoin     = "join"     // link, optional name
	SpaceOpRequests = "requests" // space
	SpaceOpApprove  = "approve"  // space, node; optional valid_for_ms (default 90 days)
	SpaceOpMembers  = "members"  // space
	SpaceOpPublish  = "publish"  // space, addresses; optional valid_for_ms (default 24h)
	SpaceOpRevoke   = "revoke"   // space, node
	SpaceOpLeave    = "leave"    // space
	SpaceOpDelete   = "delete"   // space

	// Pairbook v1 (space maps). The person key never reaches the broker:
	// the host signs maps, invites and changes, and the broker checks,
	// keeps, sends and fetches them.
	SpaceOpMapAccept      = "map_accept"       // lineage, epoch, person, at → acceptance, workspace_key
	SpaceOpMapPublish     = "map_publish"      // directory, record (MapPut) → mark
	SpaceOpMapCurrent     = "map_current"      // space → record (SignedSpaceMap), mark
	SpaceOpMapChanges     = "map_changes"      // space → changes
	SpaceOpMapDrop        = "map_drop"         // space, digest
	SpaceOpMapInvite      = "map_invite"       // space, record (SignedMapInvite)
	SpaceOpMapInviteFetch = "map_invite_fetch" // link → record (SignedMapInvite)
	SpaceOpMapSubmit      = "map_submit"       // space or link, record (SignedChange), token for a join
	SpaceOpMapRefresh     = "map_refresh"      // space → mark
	SpaceOpMapStatus      = "map_status"       // → maps
	SpaceOpMapAddress     = "map_address"      // space, addresses, valid_for_ms (≤ 24h): publish this workspace's address, kept and renewed
	SpaceOpMapUnpublish   = "map_unpublish"    // space: stop hosting: forget the kept address and delete the record
	SpaceOpMapEnroll      = "map_enroll"       // link (an organization join link), name → enroll: pins the space, starts enrolling this workspace
	SpaceOpMapEnrollSend  = "map_enroll_send"  // space, enrollment, record (the person's join) → enroll_state
	SpaceOpMapEnrollState = "map_enroll_state" // space, enrollment → enroll_state
	SpaceOpMapShare       = "map_share"        // space, agent: list the agent in the space (advertises it; messaging stays with contact sharing)
	SpaceOpMapUnshare     = "map_unshare"      // space, agent: stop listing it
	SpaceOpMapPeople      = "map_people"       // space → people: who this workspace may see, online and listed agents; status_known false if the Pairbook keeps none
	SpaceOpMapRetry       = "map_retry"        // contact: read again now the maps of the spaces whose lapsed maps hold it paused (#608)
	SpaceOpMapName        = "map_name"         // space, node, name: what the space's Pairbook calls the machine node, one of this person's; an empty name removes it

	// Group rooms (#628). group is the group's ID as the Pairbook lists it.
	SpaceOpMapGroupRooms    = "map_group_rooms"    // space → group_rooms: this person's groups, each one's room and the join requests either way
	SpaceOpMapGroupClaim    = "map_group_claim"    // space, group, room: host room for the group; one workspace holds a group's room
	SpaceOpMapGroupRelease  = "map_group_release"  // space, group: stop being listed as host; the room and its members stay
	SpaceOpMapGroupAsk      = "map_group_ask"      // space, group, contact, claim, room, agents: ask the group's host, as listed, to admit these agents of this workspace
	SpaceOpMapGroupWithdraw = "map_group_withdraw" // space, group: take the request back; a membership already granted stays
	SpaceOpMapGroupDecide   = "map_group_decide"   // space, group, contact, claim, pairing, request_seq, decision (accept|decline), agents (accept: those to add; none = all asked)

	// ErrSpace is a refused space operation; the detail names why.
	ErrSpace            = "space_refused"
	ErrSpaceUnreachable = "space_unreachable"

	// CapabilitySpaces: the broker serves operator_space.
	CapabilitySpaces = "spaces"
	// CapabilitySpaceTabs: map_status also returns named pins for the chat.
	CapabilitySpaceTabs = "space_tabs"
)

// SpaceRequest is one space operation. Space may be empty when exactly one
// space is pinned; otherwise the broker refuses and names the pins.
type SpaceRequest struct {
	Op        string   `json:"op"`
	Space     string   `json:"space,omitempty"`
	Directory string   `json:"directory,omitempty"`    // create: https://HOST[:PORT]
	ID        string   `json:"id,omitempty"`           // create: explicit space ID; random when empty
	Name      string   `json:"name,omitempty"`         // create, join: this workspace's name in the space; the pairing name when empty
	Link      string   `json:"link,omitempty"`         // join: the invite link
	Node      string   `json:"node,omitempty"`         // approve, revoke: the member's key ID; map_name: the machine's
	Addresses []string `json:"addresses,omitempty"`    // publish: HOST:PORT
	ValidFor  int64    `json:"valid_for_ms,omitempty"` // invite, approve, publish

	// v1 fields. Record is the pairbook record the op names, as JSON.
	Record  json.RawMessage `json:"record,omitempty"`
	Digest  string          `json:"digest,omitempty"`  // map_drop: 64 hex
	Token   string          `json:"token,omitempty"`   // map_submit (join): the invite secret; never logged or echoed
	Lineage string          `json:"lineage,omitempty"` // map_accept: 64 hex
	Epoch   uint64          `json:"epoch,omitempty"`   // map_accept
	Person  string          `json:"person,omitempty"`  // map_accept: person key ID
	At      time.Time       `json:"at,omitempty"`      // map_accept
	Until   time.Time       `json:"until,omitempty"`   // map_submit (join): the invite's expiry; the join isn't retried after it

	Enrollment string `json:"enrollment,omitempty"` // map_enroll_send, map_enroll_state
	Agent      string `json:"agent,omitempty"`      // map_share, map_unshare
	Contact    string `json:"contact,omitempty"`    // map_retry: the paused contact's key

	Group      string   `json:"group,omitempty"`       // map_group_*: the group's ID
	Room       string   `json:"room,omitempty"`        // map_group_claim: the room to host for it; map_group_ask: the room as listed
	Agents     []string `json:"agents,omitempty"`      // map_group_ask, map_group_decide
	RequestSeq uint64   `json:"request_seq,omitempty"` // map_group_decide: the request decided on, as listed
	Claim      string   `json:"claim,omitempty"`       // map_group_decide, map_group_ask: the claim as listed
	Pairing    int64    `json:"pairing,omitempty"`     // map_group_decide: the pairing it was listed in
	Decision   string   `json:"decision,omitempty"`    // map_group_decide: accept or decline
}

// SpaceRetry is one space's map read again by map_retry: ok, or why not
// (still unreachable is an outcome, not an error).
type SpaceRetry struct {
	Space string `json:"space"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// SpaceResult answers a space operation.
type SpaceResult struct {
	Pins []SpacePin `json:"pins,omitempty"` // list, create, join, map_status
	// SpaceName is the space's label as kept after this read (#515):
	// map_people reads it again with the roster, so a rename shows at once.
	SpaceName string        `json:"space_name,omitempty"`
	Invite    string        `json:"invite,omitempty"`   // invite: the link, a secret shown to the operator only
	Members   []SpaceMember `json:"members,omitempty"`  // members: verified against the pin
	Requests  []SpaceMember `json:"requests,omitempty"` // requests: verified pending requests

	// v1 results.
	Record       json.RawMessage   `json:"record,omitempty"`        // map_current, map_invite_fetch
	Changes      []json.RawMessage `json:"changes,omitempty"`       // map_changes
	Invites      []string          `json:"invites,omitempty"`       // map_changes: per change, a join's invite state by this owner's ledger, else ""
	Mark         *SpaceMark        `json:"mark,omitempty"`          // map_publish, map_current, map_refresh
	Acceptance   []byte            `json:"acceptance,omitempty"`    // map_accept
	WorkspaceKey []byte            `json:"workspace_key,omitempty"` // map_accept
	Maps         []SpaceMapStatus  `json:"maps,omitempty"`          // map_status
	Stale        bool              `json:"stale,omitempty"`         // map_publish: another map won; fetch and fold again

	Enroll      *SpaceEnroll      `json:"enroll,omitempty"`       // map_enroll
	EnrollState *SpaceEnrollState `json:"enroll_state,omitempty"` // map_enroll_send, map_enroll_state
	People      []SpacePerson     `json:"people,omitempty"`       // map_people
	StatusKnown bool              `json:"status_known,omitempty"` // map_people: the Pairbook reported status
	Shares      []string          `json:"shares,omitempty"`       // map_share, map_unshare: the agents now listed
	Retried     []SpaceRetry      `json:"retried,omitempty"`      // map_retry
	GroupRooms  []SpaceGroupRoom  `json:"group_rooms,omitempty"`  // map_group_*
	// GroupRoomsUnread: a map_group_* change was made, but the list couldn't
	// be read afterwards, for this reason. The change stands.
	GroupRoomsUnread string `json:"group_rooms_unread,omitempty"`
}

// SpacePerson is a person and the status of their workspaces this
// workspace may see.
type SpacePerson struct {
	Person     string           `json:"person"`
	Name       string           `json:"name"`
	Role       string           `json:"role"`
	Workspaces []SpaceWorkspace `json:"workspaces"`
}

// SpaceWorkspace is one workspace's status and the agents it lists.
type SpaceWorkspace struct {
	Workspace string `json:"workspace"`
	// Name is the machine's own name, from the record its key signed
	// (#557); empty for a machine that has none, shown as "Unnamed · key".
	Name string `json:"name,omitempty"`
	// GivenName is what this space's Pairbook calls the machine, set
	// there by an admin or the machine's owner; shown over Name, in this
	// space. It decides nothing else.
	GivenName string       `json:"given_name,omitempty"`
	Online    bool         `json:"online"`
	LastSeen  time.Time    `json:"last_seen,omitzero"`
	Agents    []SpaceAgent `json:"agents,omitempty"`
	// Readers are the apps reading that machine's own inbox now (#497),
	// never among its shared Agents.
	Readers []SpaceReader `json:"readers,omitempty"`
}

// SpaceReader is an app reading a machine's own inbox, as its space lists
// it.
type SpaceReader struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

// SpaceAgent is an agent a workspace lists in a space.
type SpaceAgent struct {
	Name    string `json:"name"`
	Role    string `json:"role,omitempty"`
	Summary string `json:"summary,omitempty"`
	// Reach is the local contact's current sharing knowledge (#586).
	// Missing means this broker did not annotate the agent (or it is ours).
	Reach string `json:"reach,omitempty"`
	Why   string `json:"why,omitempty"`
}

const (
	SpaceReachYes     = "yes"
	SpaceReachNo      = "no"
	SpaceReachUnknown = "unknown"
	SpaceNotConnected = "not_connected"
	SpaceNotShared    = "not_shared"
)

// SpaceEnroll is a started enrollment: what the host signs the join with
// (the space, the map to base it on, the challenge whose SHA-256 is its
// token hash) and where the person confirms it.
type SpaceEnroll struct {
	Space      string    `json:"space"`
	Enrollment string    `json:"enrollment"`
	Challenge  []byte    `json:"challenge"`
	Base       SpaceMark `json:"base"`
	Code       string    `json:"code"`
	URL        string    `json:"url"`
	ExpiresAt  time.Time `json:"expires_at"`
	// Proved: the broker already sent this workspace's own proof (an
	// organization space whose people are accounts): no person's join is
	// needed, only the browser confirmation. Workspace is the key it proved.
	Proved    bool   `json:"proved,omitempty"`
	Workspace string `json:"workspace,omitempty"`
}

// SpaceEnrollState is an enrollment's state; Base, when stale, is the map
// the join is signed on again.
type SpaceEnrollState struct {
	State string     `json:"state"`
	Base  *SpaceMark `json:"base,omitempty"`
}

// Invite states map_changes gives a join: issued here and live; expired or
// given to another change; or not issued here (the host leaves the join
// pending rather than rejecting it).
const (
	InviteLive    = "live"
	InviteSpent   = "spent"
	InviteUnknown = "unknown"
)

// SpaceMark is a map's place: its version and digest (64 hex).
type SpaceMark struct {
	Version uint64 `json:"version"`
	Digest  string `json:"digest"`
}

// SpaceMapStatus is how one pinned space stands under its map.
type SpaceMapStatus struct {
	Space     string     `json:"space"`
	State     string     `json:"state"` // pending (no map with us yet) | active | expired | refused
	Mark      *SpaceMark `json:"mark,omitempty"`
	ExpiresAt time.Time  `json:"expires_at,omitempty"`
	Refresh   string     `json:"refresh_error,omitempty"`
	Managed   []string   `json:"managed,omitempty"` // contacts this space connected
	Refused   []string   `json:"refused,omitempty"` // workspaces the operator refused
	// ListedAgentCount is how many agents this workspace lists in the space.
	// Absent when the broker has no count.
	ListedAgentCount *int `json:"listed_agent_count,omitempty"`
}

// SpacePin is a space this workspace created or joined.
type SpacePin struct {
	Space     string    `json:"space"`
	Owner     string    `json:"owner"`     // the owner key ID this workspace trusts
	Directory string    `json:"directory"` // https://HOST[:PORT]
	JoinedAt  time.Time `json:"joined_at"`
	Owned     bool      `json:"owned,omitempty"` // this workspace is the owner
	// Name is the space's label as its Pairbook last gave it (#515): a
	// caption only, never identity; absent until one was read.
	Name string `json:"name,omitempty"`
	// Relay is how this workspace's listen slot on the space's relay
	// stands (desktop#138); absent while it keeps none there: hosting,
	// paused, not bound yet, or before the first try.
	Relay *SpaceRelayHealth `json:"relay,omitempty"`
}

// SpaceRelayHealth is a space's relay slot: when it last opened, and
// since when and why it hasn't since. Peers in the space reach this
// workspace through the slot.
type SpaceRelayHealth struct {
	LastOpen     *time.Time `json:"last_open,omitempty"`     // when the slot was last found open
	FailingSince *time.Time `json:"failing_since,omitempty"` // the current run of failures; absent while open
	Cause        string     `json:"cause,omitempty"`         // RelayCause*: the latest failure's class
	Refusal      string     `json:"refusal,omitempty"`       // the relay's reason, when it had no room (#793); Cause is then "unreachable"
}

// Why a relay slot didn't open.
const (
	RelayCauseTimeout     = "timeout"     // the relay or its Pairbook didn't answer in time
	RelayCauseUnreachable = "unreachable" // the relay or its Pairbook refused or couldn't be found
	RelayCauseNoRelay     = "no_relay"    // the space's Pairbook serves no relays
)

// SpaceMember is a member or a pending request.
type SpaceMember struct {
	Node string    `json:"node"` // key ID
	Name string    `json:"name"`
	Role string    `json:"role,omitempty"` // members only
	At   time.Time `json:"at"`             // a member's expiry, a request's time
}

// Decisions map_group_decide takes.
const (
	GroupDecisionAccept  = "accept"
	GroupDecisionDecline = "decline"
)

// CapabilityGroupRooms: the broker serves the map_group_* space ops.
const CapabilityGroupRooms = "group_rooms"

// SpaceGroupRoom is one group this workspace's person is in, by the
// space's verified map, and the room a member's workspace hosts for it.
type SpaceGroupRoom struct {
	Group string `json:"group"` // the group's ID
	Name  string `json:"name"`  // its name in the verified map
	// Room is the hosted room's name on its host; empty while no workspace
	// hosts one, or while the listed host isn't a member of the group.
	Room     string `json:"room,omitempty"`
	Host     string `json:"host,omitempty"`      // the host's workspace key
	Claim    string `json:"claim,omitempty"`     // the host's claim on the room: map_group_ask names it back
	HostName string `json:"host_name,omitempty"` // what this workspace calls it, when it is a contact
	Hosted   bool   `json:"hosted,omitempty"`    // this workspace is the host
	// Connected: the host is a contact of this workspace now. A request
	// can only be made of a connected host.
	Connected bool `json:"connected,omitempty"`
	// Drift says, for a room this workspace hosted, why the directory no
	// longer lists it so. The room and its members are untouched.
	Drift string `json:"drift,omitempty"`
	// Ask is this workspace's own request to the host, if it made one.
	Ask *SpaceGroupAsk `json:"ask,omitempty"`
	// Requests are the requests held as host, oldest first. A request's
	// outcome is what was decided then, not who is in the room now.
	Requests []SpaceGroupRequest `json:"requests,omitempty"`
	// Members, for a room hosted here, is who of other workspaces is in the
	// room now, however each got there. MembersUnread: they couldn't be
	// read, so an empty list says nothing.
	Members       []SpaceGroupMembers `json:"members,omitempty"`
	MembersUnread bool                `json:"members_unread,omitempty"`
}

// SpaceGroupMembers is one workspace's agents in a room hosted here now,
// and what the verified map says of its person and the room's group.
type SpaceGroupMembers struct {
	Contact string   `json:"contact"`
	Name    string   `json:"name,omitempty"`
	Agents  []string `json:"agents"`
	Roster  string   `json:"roster"` // member, not_member or unknown
	// Unshared are the members among Agents that this workspace last heard
	// their workspace no longer shares: they stay members and get no room
	// posts. SharingUnread: that couldn't be read.
	Unshared      []string `json:"unshared,omitempty"`
	SharingUnread bool     `json:"sharing_unread,omitempty"`
}

// SpaceGroupAsk is this workspace's request to join a group's room.
type SpaceGroupAsk struct {
	Agents []string `json:"agents,omitempty"`
	State  string   `json:"state"` // asked or withdrawn
	// Outcome is the host's answer to exactly this request: accepted (with
	// Added), declined or ended; empty while there is none.
	Outcome string   `json:"outcome,omitempty"`
	Added   []string `json:"added,omitempty"`
	// Waiting: the host hasn't received the request yet. Reason is why it
	// dropped it for good; NeedsUpdate that its Pairtask is too old for
	// requests.
	Waiting     bool   `json:"waiting,omitempty"`
	Reason      string `json:"reason,omitempty"`
	NeedsUpdate bool   `json:"needs_update,omitempty"`
}

// SpaceGroupRequest is one workspace's request to join a room hosted here.
// It admits nobody: map_group_decide does.
type SpaceGroupRequest struct {
	Contact    string   `json:"contact"`
	Name       string   `json:"name,omitempty"`
	Agents     []string `json:"agents,omitempty"`
	State      string   `json:"state"` // asked or withdrawn
	RequestSeq uint64   `json:"request_seq"`
	// Claim and Pairing pin a decision to this request as listed: request
	// numbers start again under a new claim and in a new pairing.
	Claim   string    `json:"claim"`
	Pairing int64     `json:"pairing"`
	At      time.Time `json:"at"`
	// Roster is what the verified map says now: member, not_member, or
	// unknown while no current map is held.
	Roster  string   `json:"roster"`
	Outcome string   `json:"outcome,omitempty"` // accepted, declined or ended
	Added   []string `json:"added,omitempty"`
}

// Roster values of a SpaceGroupRequest.
const (
	GroupRosterMember    = "member"
	GroupRosterNotMember = "not_member"
	GroupRosterUnknown   = "unknown"
)
