package space

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/pairtask/pairtask/internal/buildinfo"
	"github.com/pairtask/pairtask/pairbook"
)

// Status in a v1 space: this workspace's heartbeat, the agents it lists in
// the space, and who is online. The list advertises agents; who may
// message them is still each workspace's own sharing.

// ErrNoStatus: the Pairbook has no status calls (an older one). Membership
// still comes from the signed map; only status is unknown.
var ErrNoStatus = errors.New("space: this Pairbook doesn't keep status")

// Agent is one agent a workspace lists in a space.
type Agent struct {
	Name    string `json:"name"`
	Role    string `json:"role,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// Reader is an app reading a machine's own inbox (#497): a Desktop's MCP
// client in "shares your inbox" mode, with a session attached now. Readers
// travel apart from the agents a workspace shares, so no client can take
// one for a shared agent; a Pairbook that doesn't know them ignores them.
type Reader struct {
	Name  string `json:"name"`
	State string `json:"state"` // "connected"
}

// WorkspaceStatus is one workspace's status as the Pairbook reports it.
type WorkspaceStatus struct {
	Workspace string    `json:"workspace"`
	Online    bool      `json:"online"`
	LastSeen  time.Time `json:"last_seen,omitzero"`
	Agents    []Agent   `json:"agents,omitempty"`
	Readers   []Reader  `json:"readers,omitempty"` // its default readers (#497)
	// NameRecord is the machine's own signed name (#557), passed on as the
	// machine sent it; the reader verifies it against Workspace.
	NameRecord *pairbook.SignedName `json:"name_record,omitempty"`
	// GivenName is the machine's central name: the Pairbook's word, not
	// the machine's, and only displayed.
	GivenName string `json:"given_name,omitempty"`
}

// PersonStatus is one person and the workspaces of theirs shown to this
// workspace.
type PersonStatus struct {
	Person     string            `json:"person"`
	Name       string            `json:"name"`
	Role       string            `json:"role"`
	Workspaces []WorkspaceStatus `json:"workspaces"`
}

// Statuser is the status calls of a v1 Pairbook.
type Statuser interface {
	Heartbeat(ctx context.Context, pin Pin) error
	PublishAgents(ctx context.Context, pin Pin, agents []Agent, readers []Reader) error
	Status(ctx context.Context, pin Pin) ([]PersonStatus, error)
}

var _ Statuser = (*Client)(nil)

// Heartbeat tells pin's Pairbook this workspace is online.
func (c *Client) Heartbeat(ctx context.Context, pin Pin) error {
	return statusErr(c.v1(ctx, pin, request{method: http.MethodPut, path: mapPath(pin, "/presence")}, nil))
}

// Presence is what a heartbeat tells the Pairbook besides being online:
// the client's version, the map it holds, and the proof a Pairbook asked
// for. All of it is signed with the request.
type Presence struct {
	ClientVersion string `json:"client_version,omitempty"`
	// Build is the exact build behind ClientVersion when it says more; OS
	// the system ("macOS 15.6"); AppVersion the Desktop app this agent
	// ships in ("1.1254.0"), absent outside one (pairbook#23). An older
	// Pairbook ignores them.
	Build      string                   `json:"build,omitempty"`
	OS         string                   `json:"os,omitempty"`
	AppVersion string                   `json:"app_version,omitempty"`
	Mark       *MarkView                `json:"mark,omitempty"`
	Proof      *pairbook.SignedOrgProof `json:"proof,omitempty"`
	// NameRecord is this machine's name, signed by its own key (#557): the
	// Pairbook keeps the newest and passes it on unchanged. An older
	// Pairbook ignores it.
	NameRecord *pairbook.SignedName `json:"name_record,omitempty"`
}

// MarkView is a map mark as the heartbeat names it.
type MarkView struct {
	Version uint64 `json:"version"`
	Digest  string `json:"digest"` // lowercase hex
}

// PresenceReply is what a Pairbook may ask back: a proof over Prove (hex
// of 16 bytes), to carry this workspace over to a format-3 map.
type PresenceReply struct {
	Prove string `json:"prove,omitempty"`
}

// Presencer is a Pairbook that takes a heartbeat with Presence.
type Presencer interface {
	Presence(ctx context.Context, pin Pin, p Presence) (PresenceReply, error)
}

var _ Presencer = (*Client)(nil)

// Presence sends a heartbeat carrying p.
func (c *Client) Presence(ctx context.Context, pin Pin, p Presence) (PresenceReply, error) {
	var out PresenceReply
	err := c.v1(ctx, pin, request{method: http.MethodPut, path: mapPath(pin, "/presence"), body: p}, &out)
	return out, statusErr(err)
}

// ClientVersion is the version this binary was built as, or "dev".
func ClientVersion() string { return buildinfo.Version() }

// PublishAgents replaces the agents this workspace lists in pin's space,
// and its default readers beside them.
func (c *Client) PublishAgents(ctx context.Context, pin Pin, agents []Agent, readers []Reader) error {
	if agents == nil {
		agents = []Agent{}
	}
	if readers == nil {
		readers = []Reader{} // an empty list clears them
	}
	body := struct {
		Agents  []Agent  `json:"agents"`
		Readers []Reader `json:"readers"`
	}{agents, readers}
	return statusErr(c.v1(ctx, pin, request{method: http.MethodPut, path: mapPath(pin, "/agents"), body: body}, nil))
}

// Status is the people this workspace's map lets it see, with status.
func (c *Client) Status(ctx context.Context, pin Pin) ([]PersonStatus, error) {
	var out []PersonStatus
	err := c.v1(ctx, pin, request{method: http.MethodGet, path: mapPath(pin, "/status")}, &out)
	return out, statusErr(err)
}

// statusErr reads a Pairbook without the status calls, which answers a
// route it doesn't know with a bare 404 or 405, as ErrNoStatus.
func statusErr(err error) error {
	var refused *Refusal
	if !errors.As(err, &refused) || refused.Code == "not_found" {
		return err
	}
	switch refused.Status {
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return ErrNoStatus
	}
	return err
}
