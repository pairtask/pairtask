// Package view works out what the Desktop window shows for a screen, from
// what the agent's tools answered, so every client draws the same rows: the
// web page, the Mac's own views and, later, other platforms. It reads
// nothing itself and decides nothing: its functions turn inputs into words
// and states (designs/desktop-view-api/v0.md).
//
// It is served only to the window, by `pairtask-desktop view`, never on the
// MCP server agent sessions share: a peer's detail is the operator's.
package view

// Schema is the answer's shape; a client that doesn't know it falls back to
// the web detail.
const Schema = 1

// ReadState is how a section's data stands, so a client never shows a read
// still under way, or one that failed, as "0" or "None".
type ReadState string

const (
	ReadOK          ReadState = "ok"
	ReadBusy        ReadState = "busy"
	ReadUnavailable ReadState = "unavailable"
	ReadIncomplete  ReadState = "incomplete"
	ReadLastKnown   ReadState = "last_known"
	ReadHidden      ReadState = "hidden"
)

// Request is one ask from the window, one JSON line.
type Request struct {
	ID    int64  `json:"id"`
	View  string `json:"view"`
	Key   string `json:"key"`
	Local Local  `json:"local"`
	Since string `json:"since,omitempty"`
}

// Answer is one reply, one JSON line. Peer is complete whenever present;
// Unchanged answers carry only the envelope.
type Answer struct {
	ID        int64     `json:"id"`
	Schema    int       `json:"schema"`
	Key       string    `json:"key"`
	Epoch     int64     `json:"epoch"`
	Rev       string    `json:"rev"`
	Unchanged bool      `json:"unchanged,omitempty"`
	Peer      *PeerView `json:"peer,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// Local is what lives in the window today and shapes the words: names
// given on this Mac, names last known for machines, and how times read.
type Local struct {
	Labels map[string]string `json:"labels,omitempty"`
	// AgentLabels name this Mac's agents by their apps; OwnInbox are the
	// apps with an inbox of their own (agent_clients, the window's).
	AgentLabels map[string]string `json:"agent_labels,omitempty"`
	OwnInbox    []string          `json:"own_inbox,omitempty"`
	LastNames   map[string]string `json:"last_names,omitempty"`
	Clock       Clock             `json:"clock"`
	Now         string            `json:"now,omitempty"` // RFC 3339; empty for the process's clock
}

// Clock is this Mac's time style.
type Clock struct {
	Zone   string `json:"zone,omitempty"` // IANA time zone of the window
	H24    bool   `json:"h24"`
	Locale string `json:"locale,omitempty"`
}

// Line is one line of words and its tone.
type Line struct {
	Text string `json:"text"`
	Tone string `json:"tone"` // normal | warn | off
}

// PeerView is one machine's detail.
type PeerView struct {
	ClockZone  string         `json:"clock_zone,omitempty"` // actual zone used, when requested
	Title      string         `json:"title"`
	OtherNames []string       `json:"other_names"`
	Status     Line           `json:"status"`
	Dot        string         `json:"dot"` // on | behind | hollow | ""
	State      ReadState      `json:"state"`
	Check      *Line          `json:"check,omitempty"`
	LinkCard   *LinkCard      `json:"link,omitempty"`
	Actions    []Action       `json:"actions"`
	Banners    []Line         `json:"banners"`
	Paired     bool           `json:"paired"`
	Tabs       []Tab          `json:"tabs"`
	Overview   Overview       `json:"overview"`
	Sharing    SharingSection `json:"sharing"`
	Trust      TrustSection   `json:"trust"`
	Rooms      RoomsSection   `json:"rooms"`
	Files      FilesSection   `json:"files"`

	epoch int64 // the pairing the view describes, after the session's fill; never sent
}

// Epoch is the pairing epoch the view describes, read from the same input
// the view was made from (the session's retained contact included).
func (v PeerView) Epoch() int64 { return v.epoch }

// LinkCard is the card that says how the link stands, when there is one.
type LinkCard struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	Tone  string `json:"tone"`
}

// Action is something a row offers; v0 only describes it.
type Action struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Enabled bool     `json:"enabled"`
	Confirm *Confirm `json:"confirm,omitempty"`
	Input   *Input   `json:"input,omitempty"`
}

// Confirm is the question a client asks before an action.
type Confirm struct {
	Title  string `json:"title"`
	Text   string `json:"text"`
	Button string `json:"button"`
}

// Input is the one field an action takes.
type Input struct {
	Placeholder string `json:"placeholder"`
	Value       string `json:"value"`
	Max         int    `json:"max"`
}

// Tab is one of a paired machine's tabs; Count only when State is ok.
type Tab struct {
	ID    string    `json:"id"`
	Label string    `json:"label"`
	State ReadState `json:"state"`
	Count *int      `json:"count,omitempty"`
}

// Agent is one of the machine's agents, as a tile.
type Agent struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Copy      string `json:"copy"`
	CopyLabel string `json:"copy_label"`
	Reachable bool   `json:"reachable"`
	Why       string `json:"why,omitempty"`
	Connect   string `json:"connect,omitempty"`
}

// Recent is one of the newest messages with the machine.
type Recent struct {
	ID     string `json:"id"`
	Who    string `json:"who"`
	When   string `json:"when"`
	Text   string `json:"text"`
	State  string `json:"state"`
	Tone   string `json:"tone"`
	Unread bool   `json:"unread"`
}

// Overview is the paired machine's first tab.
type Overview struct {
	AgentsHead string       `json:"agents_head"`
	Agents     []Agent      `json:"agents"`
	Notes      []string     `json:"notes"`
	Recent     []Recent     `json:"recent"`
	Summary    []SummaryRow `json:"summary"`
}

// SummaryRow is one of Overview's lines, each leading to its tab.
type SummaryRow struct {
	Tab    string    `json:"tab"`
	Label  string    `json:"label"`
	State  ReadState `json:"state"`
	Text   string    `json:"text"`
	Action string    `json:"action"`
}

// The sections: State says how their read stands; Rows [] means read,
// nothing there.
type SharingSection struct {
	State ReadState  `json:"state"`
	Note  string     `json:"note,omitempty"`
	Rows  []ShareRow `json:"rows"`
}

type ShareRow struct {
	AgentID string `json:"agent_id"`
	Label   string `json:"label"`
	On      bool   `json:"on"`
	Enabled bool   `json:"enabled"`
	Why     string `json:"why"`
}

type TrustSection struct {
	State ReadState  `json:"state"`
	Note  string     `json:"note,omitempty"`
	Rows  []TrustRow `json:"rows"`
}

type TrustRow struct {
	KeyID   string   `json:"key_id"`
	Text    string   `json:"text"`
	Actions []Action `json:"actions,omitempty"`
}

type RoomsSection struct {
	State ReadState `json:"state"`
	Note  string    `json:"note,omitempty"`
	Rows  []RoomRow `json:"rows"`
}

type RoomRow struct {
	Room    string   `json:"room"`
	Title   string   `json:"title"`
	Host    string   `json:"host"`              // the host machine's identity key
	Members []string `json:"members,omitempty"` // who of this machine is in it: "You", then "@agent"s
	Actions []Action `json:"actions"`
}

type FilesSection struct {
	State ReadState `json:"state"`
	Note  string    `json:"note,omitempty"`
	Rows  []FileRow `json:"rows"`
}

type FileRow struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Text    string   `json:"text"`
	Size    int64    `json:"size"`
	Actions []Action `json:"actions"`
}
