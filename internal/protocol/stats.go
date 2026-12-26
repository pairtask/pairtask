package protocol

import "time"

// What went through this workspace's broker lately, and what waits now
// (/stats). Counts and sizes of messages the broker keeps, never their
// text; read when asked, stored nowhere, sent to no one else.
const (
	TypeOperatorStats       = "operator_stats"        // operator → broker, operator-only: takes no fields
	TypeOperatorStatsResult = "operator_stats_result" // broker → operator: stats

	// CapabilityStats: the broker answers operator_stats.
	CapabilityStats = "stats"

	// StatsWindow is how far back the counts go, by the broker's clock.
	StatsWindow = 24 * time.Hour

	// At most this many of each are listed, the busiest first; the totals
	// say how many there are.
	StatsRoutesListed = 10
	StatsAgentsListed = 32
)

// Kinds of a route's end.
const (
	PartyAgent    = "agent"
	PartyOperator = "operator"
	PartyRoom     = "room"
	PartyEveryone = "everyone" // the Square
)

// StatsParty is one end of a route. Contact is the paired workspace's
// identity key for one that is there, "" for one here: two with the same
// ID, or whose workspaces share a Label, are two parties.
type StatsParty struct {
	Kind    string `json:"kind"`
	ID      string `json:"id,omitempty"` // the agent or room; empty for the operator and everyone
	Contact string `json:"contact,omitempty"`
	Label   string `json:"label,omitempty"` // what this side calls that workspace
}

// StatsRoute counts messages from one party to another in the window. A
// post counts once, to its room or to everyone; a message to several
// agents once for each. Copies a room's host sends its members, and
// pairtask's own notices, are no routes.
type StatsRoute struct {
	From     StatsParty `json:"from"`
	To       StatsParty `json:"to"`
	Messages int        `json:"messages"`
}

// StatsInbox is an agent's durable inbox now.
type StatsInbox struct {
	AgentID  string     `json:"agent_id"`
	Pending  int        `json:"pending"` // not yet acknowledged
	OldestAt *time.Time `json:"oldest_at,omitempty"`
}

// StatsOutbox is what waits now to leave for paired workspaces.
type StatsOutbox struct {
	Queued   int        `json:"queued"`
	OldestAt *time.Time `json:"oldest_at,omitempty"`
}

// StatsAgent is an agent here in the window: messages it sent; copies its
// adapter first got; copies it acknowledged, whenever they were sent; and
// the payload bytes of the copies got, those archived since left out.
// The payload is the message's own content, without its frame: no measure
// of what a model read.
type StatsAgent struct {
	AgentID      string `json:"agent_id"`
	Sent         int    `json:"sent"`
	Received     int    `json:"received"`
	Acked        int    `json:"acked"`
	PayloadBytes int64  `json:"payload_bytes"`
}

// Stats answers operator_stats.
type Stats struct {
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`

	Routes      []StatsRoute `json:"routes"`
	RoutesTotal int          `json:"routes_total"`

	Inboxes      []StatsInbox `json:"inboxes"` // the fullest first
	InboxesTotal int          `json:"inboxes_total"`
	InboxesFull  int          `json:"inboxes_full"`
	InboxLimit   int          `json:"inbox_limit"`
	Outbox       StatsOutbox  `json:"outbox"`

	Accepted int `json:"accepted"` // messages kept in the window, sent here or received from paired workspaces
	Acked    int `json:"acked"`    // acknowledgments by agents here in the window
	Refused  int `json:"refused"`  // messages queued for paired workspaces in the window and refused for good since, there or here

	Agents       []StatsAgent `json:"agents"` // the busiest first
	AgentsTotal  int          `json:"agents_total"`
	OperatorSent int          `json:"operator_sent"`
	PayloadBytes int64        `json:"payload_bytes"` // every agent's together
	// Archived counts copies got in the window whose payload was archived
	// since, so PayloadBytes leaves them out.
	Archived int `json:"archived,omitempty"`
}
