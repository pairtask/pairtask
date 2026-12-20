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
	unknown := in.failedRead("check_inbox") && in.Inbox == nil
	activityError := in.failedRead("check_inbox")
	var shared []string
	if in.Inbox != nil {
		shared = in.Inbox.Shared
	}
	broker, read := brokerAgents(in.Agents)
	here := slices.Clone(broker)
	for _, id := range local.OwnInbox {
		if !slices.Contains(here, id) {
			here = append(here, id)
		}
	}
	ids := slices.Clone(here)
	for _, id := range shared {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	out := SharingSection{State: ReadOK, Rows: []ShareRow{}}
	switch {
	case unknown:
		out.State = ReadUnavailable
	case activityError:
		out.State = ReadLastKnown
	}
	for _, id := range ids {
		on := slices.Contains(shared, id)
		registered := !read || slices.Contains(broker, id)
		known := slices.Contains(here, id)
		label := agentLabel(id, local)
		row := ShareRow{AgentID: id, Label: label, On: on,
			Enabled: !(unknown || (!registered && !on)) && !in.Lent,
			Why:     shareReason(in, unknown, activityError, registered, known, on, label)}
		out.Rows = append(out.Rows, row)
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

func shareReason(in PeerInputs, unknown, activityError, registered, known, on bool, label string) string {
	switch {
	case unknown:
		if activityError {
			return "Couldn’t read this Mac’s sharing settings. Pairtask will try again."
		}
		return "Reading sharing settings…"
	case !registered && !on:
		return "Waiting for " + label + ". " + finishInboxSetup(label) + " Then turn on this switch."
	case !known:
		return "No longer on this Mac"
	case activityError:
		return "Last known setting. Couldn’t refresh sharing."
	}
	return shareLinkNote(in)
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
