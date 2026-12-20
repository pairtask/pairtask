package view

import (
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// --- Agent tiles (link-state.js agentTiles) ---

// rosterAgent is one of a machine's agents as a list gives it: a space's
// roster says whether this Mac can reach it, a directory says nothing.
type rosterAgent struct {
	Name  string `json:"name"`
	Reach string `json:"reach,omitempty"`
	Why   string `json:"why,omitempty"`
}

var agentWhy = map[string]string{
	"not_shared":    "Not shared with this machine",
	"unknown":       "Sharing not confirmed yet",
	"not_connected": "Not connected",
}

// agentTiles are the machine's agents, their heading and the notes under
// them.
func agentTiles(in PeerInputs, title string, m Machine, listed bool) (string, []Agent, []string) {
	c := in.Contact
	unconfirmed := sharingUnconfirmed(in, m, listed)
	var list []rosterAgent
	if unconfirmed != "" || linkNotUp(c) {
		list = listedAgents(in, m)
	} else {
		list = agentsOf(in, m, listed)
	}
	agents, literal := tileAgents(list)
	head := "Their agents"
	if unconfirmed == "" {
		head = tilesHead(c, title, agents)
	}
	notes := []string{}
	tiles := []Agent{}
	if len(agents) == 0 {
		empty := "Its agents appear here once it has connected to this Mac."
		if c != nil {
			empty = "They share no agents with you yet."
		}
		if unconfirmed != "" {
			empty = unconfirmed
		}
		return head, tiles, append(notes, empty)
	}
	unshared := false
	for _, a := range agents {
		t := agentTile(c, a, literal[a.Name], unconfirmed)
		if t.Why == agentWhy["not_shared"] && unconfirmed == "" {
			unshared = true
		}
		tiles = append(tiles, t)
	}
	if len(literal) > 0 {
		notes = append(notes, "These are different agents. Inside the quotes, @ is part of the ID.")
	}
	if unshared {
		notes = append(notes, "Only the owner of "+title+" can share an agent with this machine. Messages to agents that aren't shared are refused before they are sent.")
	}
	return head, tiles, notes
}

func sharingUnconfirmed(in PeerInputs, m Machine, listed bool) string {
	c := in.Contact
	if c == nil || c.UnpairedAt != nil || c.State == "unpaired" {
		return ""
	}
	switch {
	case c.State == "unreachable":
		return "Sharing unconfirmed while unreachable"
	case c.State == "paused":
		return "Sharing unconfirmed while paused"
	case in.failedRead("pair_status") || in.failedRead("check_inbox"):
		return "Sharing unconfirmed since the last refresh failed"
	case listed && !m.Fresh && (in.Inbox == nil || !in.Inbox.Fresh):
		return "Sharing unconfirmed since the team space last updated"
	}
	return ""
}

// agentsOf prefers a space's live word on reach; else the directory the
// peer sent.
func agentsOf(in PeerInputs, m Machine, listed bool) []rosterAgent {
	if in.Contact != nil && listed && m.Fresh && slices.ContainsFunc(m.Agents, func(a rosterAgent) bool { return a.Reach != "" }) {
		return m.Agents
	}
	return directoryAgents(in, "yes")
}

func listedAgents(in PeerInputs, m Machine) []rosterAgent {
	if len(m.Agents) > 0 {
		return m.Agents
	}
	return directoryAgents(in, "")
}

func directoryAgents(in PeerInputs, reach string) []rosterAgent {
	out := []rosterAgent{}
	if in.Inbox == nil {
		return out
	}
	names := slices.Clone(in.Inbox.Directory)
	slices.Sort(names)
	for _, n := range names {
		out = append(out, rosterAgent{Name: n, Reach: reach})
	}
	return out
}

// tileAgents keeps one tile per exact ID (entries that disagree become
// unknown), and marks the IDs whose usual @mention two of them share.
func tileAgents(list []rosterAgent) ([]rosterAgent, map[string]bool) {
	out := []rosterAgent{}
	at := map[string]int{}
	for _, a := range list {
		i, seen := at[a.Name]
		if !seen {
			at[a.Name] = len(out)
			out = append(out, a)
			continue
		}
		if out[i].Reach != a.Reach || out[i].Why != a.Why {
			out[i] = rosterAgent{Name: a.Name, Reach: "unknown"}
		}
	}
	labels := map[string]int{}
	for _, a := range out {
		labels[atName(a.Name)]++
	}
	literal := map[string]bool{}
	for _, a := range out {
		if labels[atName(a.Name)] > 1 {
			literal[a.Name] = true
		}
	}
	return out, literal
}

func atName(name string) string { return "@" + strings.TrimLeft(name, "@") }

func tilesHead(c *protocol.PairingContactView, title string, agents []rosterAgent) string {
	if c == nil || c.UnpairedAt != nil {
		return "Agents @ " + title
	}
	if len(agents) == 0 {
		return "Agents you can reach"
	}
	can := 0
	for _, a := range agents {
		if reachableAgent(c, a) {
			can++
		}
	}
	return "Agents you can reach · " + itoa(can) + " of " + itoa(len(agents))
}

func reachableAgent(c *protocol.PairingContactView, a rosterAgent) bool {
	if linkNotUp(c) {
		return false
	}
	return a.Reach == "yes" || a.Reach == ""
}

func agentTile(c *protocol.PairingContactView, a rosterAgent, literal bool, unconfirmed string) Agent {
	label := atName(a.Name)
	if literal {
		label = "ID “" + a.Name + "”"
	}
	t := Agent{ID: a.Name, Label: label}
	if unconfirmed != "" {
		t.Why = unconfirmed
		return t
	}
	if reachableAgent(c, a) {
		t.Reachable, t.Copy, t.CopyLabel = true, atName(a.Name), "Copy"
		if literal {
			t.Copy, t.CopyLabel = a.Name, "Copy ID"
		}
		return t
	}
	t.Why = agentReason(a)
	return t
}

func agentReason(a rosterAgent) string {
	if a.Reach == "unknown" {
		return agentWhy["unknown"]
	}
	if why, ok := agentWhy[a.Why]; ok {
		return why
	}
	return agentWhy["not_connected"]
}

// --- Recent messages (peers-page.js recentMessages, window.js) ---

// recent are the three newest messages with the machine.
func recent(in PeerInputs, peerName string, local Local, cl clock) []Recent {
	out := []Recent{}
	if in.Inbox == nil {
		return out
	}
	msgs := slices.Clone(in.Inbox.Messages)
	slices.SortStableFunc(msgs, func(a, b protocol.ContactMessageView) int { return b.CreatedAt.Compare(a.CreatedAt) })
	broker, _ := brokerAgents(in.Agents)
	for _, m := range msgs[:min(3, len(msgs))] {
		text, tone := rowState(m, cl)
		out = append(out, Recent{ID: m.ID, Who: route(m, in, peerName, broker, local), When: cl.at(&m.CreatedAt),
			Text: firstLine(m.Text), State: text, Tone: tone, Unread: unreadBy(m)})
	}
	return out
}

var unconfirmedStates = map[string]struct {
	text string
	warn bool
}{
	"queued":   {"Waiting", true},
	"expired":  {"Needs attention", true},
	"refused":  {"Needs attention", true},
	"not_sent": {"Kept here", false},
}

func rowState(m protocol.ContactMessageView, cl clock) (string, string) {
	if m.Direction == "out" {
		if u, ok := unconfirmedStates[m.State]; ok {
			if u.warn {
				return u.text, "warn"
			}
			return u.text, "normal"
		}
		if len(m.AgentAcks) > 0 {
			return "Read", "normal"
		}
		if m.State == "read" {
			if m.ReadAt != nil {
				return "Read " + cl.at(m.ReadAt), "normal"
			}
			return "Read", "normal"
		}
		return "Delivered", "normal"
	}
	if len(m.LocalAgents) == 0 {
		return "", "normal"
	}
	if unreadBy(m) {
		return "Unread", "warn"
	}
	return "Read", "normal"
}

func unreadBy(m protocol.ContactMessageView) bool {
	if m.Direction != "in" || len(m.LocalAgents) == 0 {
		return false
	}
	for _, a := range m.LocalAgents {
		if !slices.Contains(m.LocalAcks, a) {
			return true
		}
	}
	return false
}

// route is who wrote to whom: an incoming message names the sending
// machine when its sender's ID is also an agent here.
func route(m protocol.ContactMessageView, in PeerInputs, peerName string, broker []string, local Local) string {
	if m.Direction == "in" {
		from := m.From
		if from == "" {
			from = "Their operator"
		}
		place := ""
		if local.AgentLabels[m.From] != "" || slices.Contains(broker, m.From) {
			place = " at " + peerName
		}
		to := m.LocalAgents
		if len(to) == 0 {
			to = m.To
		}
		return from + place + " → " + localNames(to, local)
	}
	return sentBy(m, in, local) + " → " + theirNames(m.To)
}

func sentBy(m protocol.ContactMessageView, in PeerInputs, local Local) string {
	if m.From == "" {
		return "You"
	}
	label := agentLabel(m.From, local)
	if peerUsesName(in.Inbox, m.From) {
		return label + " (this Mac)"
	}
	return label
}

func peerUsesName(c *Conversation, name string) bool {
	if c == nil {
		return false
	}
	if slices.Contains(c.Directory, name) {
		return true
	}
	return slices.ContainsFunc(c.Messages, func(m protocol.ContactMessageView) bool { return m.Direction == "in" && m.From == name })
}

func localNames(names []string, local Local) string {
	if len(names) == 0 {
		return "you"
	}
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = agentLabel(n, local)
	}
	return strings.Join(out, ", ")
}

func theirNames(names []string) string {
	if len(names) == 0 {
		return "their operator"
	}
	return strings.Join(names, ", ")
}

func firstLine(text string) string {
	line := ""
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) != "" {
			line = l
			break
		}
	}
	if r := []rune(line); len(r) > 90 {
		return string(r[:90]) + "…"
	}
	return line
}
