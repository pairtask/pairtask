package protocol

import (
	"errors"
	"slices"
	"time"
)

// What went through this workspace's broker lately, and what waits now
// (/stats). Counts and sizes of messages the broker keeps, never their
// text; read when asked, stored nowhere, sent to no one else.
const (
	TypeOperatorStats       = "operator_stats"        // operator → broker, operator-only: stats_request, or none
	TypeOperatorStatsResult = "operator_stats_result" // broker → operator: stats

	// CapabilityStats: the broker answers operator_stats.
	CapabilityStats = "stats"

	// StatsWindow is how far back the counts go unless the request says
	// otherwise, by the broker's clock.
	StatsWindow = 24 * time.Hour

	// At most this many of each are listed, the busiest first; the totals
	// say how many there are. A request may ask for more routes.
	StatsRoutesListed       = 10
	StatsRoutesMax          = 200
	StatsDestinationsListed = 200
	StatsAgentsListed       = 32

	// ErrStatsTimeout: the range holds more than the broker counts in the
	// time it takes for it. It never answers with a part of the counts.
	ErrStatsTimeout = "stats_timeout"
)

// StatsDays are the ranges a request may ask for.
var StatsDays = []int{1, 7, 30}

// StatsRequest is what operator_stats may ask for; the zero value is the
// last day with StatsRoutesListed routes.
type StatsRequest struct {
	Days   int `json:"days,omitempty"`
	Routes int `json:"routes,omitempty"`
}

var errStatsRequest = errors.New("stats_request takes days 1, 7 or 30, and routes from 1 to 200")

// Resolve is the request with its defaults filled in.
func (r *StatsRequest) Resolve() (StatsRequest, error) {
	out := StatsRequest{Days: 1, Routes: StatsRoutesListed}
	if r == nil {
		return out, nil
	}
	if r.Days != 0 {
		out.Days = r.Days
	}
	if r.Routes != 0 {
		out.Routes = r.Routes
	}
	if !slices.Contains(StatsDays, out.Days) || out.Routes != min(max(out.Routes, 1), StatsRoutesMax) {
		return StatsRequest{}, errStatsRequest
	}
	return out, nil
}

// Window is how far back the request goes.
func (r StatsRequest) Window() time.Duration { return time.Duration(r.Days) * StatsWindow }

// Kinds of a route's end.
const (
	PartyAgent    = "agent"
	PartyOperator = "operator"
	PartyRoom     = "room"
	PartyEveryone = "everyone" // the Square
	// PartyWorkspace is a whole paired workspace, its agents and operator
	// together, or, without a contact, the agents here; a destination only.
	PartyWorkspace = "workspace"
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

// StatsDestination counts the messages agents here sent to one destination,
// each message once, however many agents it names there. The operator's own
// messages aren't in it.
type StatsDestination struct {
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
	Days  int       `json:"days"`

	Destinations      []StatsDestination `json:"destinations"`
	DestinationsTotal int                `json:"destinations_total"`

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
