package view

import (
	"encoding/json"
	"slices"
)

type agentsStatus struct {
	Agents []struct {
		AgentID   string `json:"agent_id"`
		Connected bool   `json:"connected"`
	} `json:"agents"`
}

// sharing is the Sharing tab: a switch for every agent this Mac's broker
// knows, every app with its own inbox, and every agent already allowed
// there (share.js's switches, peers-page.js's shareRow and shareReason).
func sharing(in PeerInputs, local Local) SharingSection {
	g := grantsOf(in, local)
	out := SharingSection{State: g.state(), Rows: []ShareRow{}}
	for _, id := range g.ids() {
		out.Rows = append(out.Rows, g.row(id))
	}
	return out
}

// grants is what the Sharing tab is made from.
type grants struct {
	in      PeerInputs
	local   Local
	shared  []string // what this Mac shares with the machine
	broker  []string // the agents its broker knows
	read    bool     // agents_status was read
	here    []string // the broker's agents and the own-inbox apps
	unknown bool     // nothing says what is shared
	stale   bool     // what is shared is the last known
}

func grantsOf(in PeerInputs, local Local) grants {
	g := grants{in: in, local: local, stale: in.failedRead("check_inbox")}
	g.unknown = g.stale && in.Inbox == nil
	if in.Inbox != nil {
		g.shared = in.Inbox.Shared
	}
	g.broker, g.read = brokerAgents(in.Agents)
	g.here = union(g.broker, ownInbox(in, local))
	return g
}

// ids are every switch's agent: those here, then those only granted.
func (g grants) ids() []string { return union(g.here, g.shared) }

func (g grants) state() ReadState {
	switch {
	case g.unknown:
		return ReadUnavailable
	case g.stale:
		return ReadLastKnown
	}
	return ReadOK
}

// row is one agent's switch. A grant stays removable after its app is
// gone; nothing changes on what was last known.
func (g grants) row(id string) ShareRow {
	on := slices.Contains(g.shared, id)
	registered := !g.read || slices.Contains(g.broker, id)
	enabled := !g.unknown && (registered || on) && !g.in.Lent
	label := appLabel(id, g.in, g.local)
	return ShareRow{AgentID: id, Label: label, On: on, Enabled: enabled, Why: g.reason(id, label, registered, on)}
}

func (g grants) reason(id, label string, registered, on bool) string {
	switch {
	case g.unknown:
		return "Couldn’t read this Mac’s sharing settings. Pairtask will try again."
	case !registered && !on:
		return "Waiting for " + label + ". " + finishInboxSetup(label) + " Then turn on this switch."
	case !slices.Contains(g.here, id):
		return "No longer on this Mac"
	case g.stale:
		return "Last known setting. Couldn’t refresh sharing."
	}
	return shareLinkNote(g.in)
}

// union is a, then b's items not in a, in order.
func union(a, b []string) []string {
	out := slices.Clone(a)
	for _, id := range b {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// brokerAgents are the agents agents_status lists; read is false when it
// couldn't be read.
func brokerAgents(raw json.RawMessage) (ids []string, read bool) {
	var s agentsStatus
	if raw == nil || json.Unmarshal(raw, &s) != nil {
		return nil, false
	}
	ids = []string{}
	for _, a := range s.Agents {
		ids = append(ids, a.AgentID)
	}
	return ids, true
}

// agentLabel is one of this Mac's agents by name: its app's, else its ID.
func agentLabel(id string, local Local) string {
	if name := local.AgentLabels[id]; name != "" {
		return name
	}
	return id
}

func shareLinkNote(in PeerInputs) string {
	if in.failedRead("pair_status") {
		return "Couldn’t refresh the connection status."
	}
	if in.Contact == nil {
		return ""
	}
	switch in.Contact.State {
	case "unreachable":
		return "Peer unreachable. You can still change this setting."
	case "paused":
		return "Connection paused. You can still change this setting."
	}
	return ""
}

// finishInboxSetup is app.js's two steps that finish an app's own inbox.
func finishInboxSetup(label string) string {
	app := label
	if label == "Claude Desktop" {
		app = "the Claude app"
	}
	return "Restart " + app + ". Ask it: “Check my Pairtask messages.”"
}

// ownInbox are the agent IDs of this Mac's apps with an inbox of their own.
func ownInbox(in PeerInputs, local Local) []string {
	ids := []string{}
	for _, c := range in.Clients {
		if c.Agent != "" {
			ids = append(ids, c.Agent)
		}
	}
	return union(local.OwnInbox, ids)
}

// appLabel is share.js's label: the own-inbox app's name, else the app by
// that ID, else the ID itself.
func appLabel(id string, in PeerInputs, local Local) string {
	if name := clientLabel(in.Clients, func(c Client) bool { return c.Agent == id }); name != "" {
		return name
	}
	if name := clientLabel(in.Clients, func(c Client) bool { return c.ID == id }); name != "" {
		return name
	}
	return agentLabel(id, local)
}

// clientLabel is the first named app that matches.
func clientLabel(clients []Client, match func(Client) bool) string {
	for _, c := range clients {
		if match(c) && c.Label != "" {
			return c.Label
		}
	}
	return ""
}

// inboxless are installed apps with no inbox of their own yet.
func inboxless(in PeerInputs) bool {
	return slices.ContainsFunc(in.Clients, func(c Client) bool { return (c.Installed || c.Connected) && c.Agent == "" && !c.Other })
}
