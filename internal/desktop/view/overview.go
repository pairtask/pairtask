package view

import (
	"maps"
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
	unconfirmed := sharingUnconfirmed(in, m, listed)
	agents, literal := tileAgents(agentList(in, m, listed, unconfirmed))
	head := "Their agents"
	if unconfirmed == "" {
		head = tilesHead(in.Contact, title, agents)
	}
	if len(agents) == 0 {
		return head, []Agent{}, []string{noAgents(in.Contact, unconfirmed)}
	}
	tiles := make([]Agent, 0, len(agents))
	for _, a := range agents {
		tiles = append(tiles, agentTile(in.Contact, a, literal[a.Name], unconfirmed))
	}
	return head, tiles, tileNotes(tiles, literal, title, unconfirmed)
}

// agentList is the machine's agents: as listed, while sharing can't be
// confirmed or the link isn't up; else as reach says now.
func agentList(in PeerInputs, m Machine, listed bool, unconfirmed string) []rosterAgent {
	if unconfirmed != "" || linkNotUp(in.Contact) {
		return listedAgents(in, m)
	}
	return agentsOf(in, m, listed)
}

// noAgents is the line in place of tiles: why sharing is unconfirmed, or
// that none are shared or known yet.
func noAgents(c *protocol.PairingContactView, unconfirmed string) string {
	switch {
	case unconfirmed != "":
		return unconfirmed
	case c != nil:
		return "They share no agents with you yet."
	}
	return "Its agents appear here once it has connected to this Mac."
}

// tileNotes explain the tiles: two IDs that look alike, and who can share
// one that isn't.
func tileNotes(tiles []Agent, literal map[string]bool, title, unconfirmed string) []string {
	notes := []string{}
	if len(literal) > 0 {
		notes = append(notes, "These are different agents. Inside the quotes, @ is part of the ID.")
	}
	unshared := slices.ContainsFunc(tiles, func(t Agent) bool { return t.Why == agentWhy["not_shared"] })
	if unshared && unconfirmed == "" {
		notes = append(notes, "Only the owner of "+title+" can share an agent with this machine. Messages to agents that aren't shared are refused before they are sent.")
	}
	return notes
}

func sharingUnconfirmed(in PeerInputs, m Machine, listed bool) string {
	c := in.Contact
	if !confirmable(c) {
		return ""
	}
	switch {
	case c.State == "unreachable":
		return "Sharing unconfirmed while unreachable"
	case c.State == "paused":
		return "Sharing unconfirmed while paused"
	case sharedOnly(in):
		return "Sharing unconfirmed since the last refresh failed"
	case listed && staleRoster(in, m):
		return "Sharing unconfirmed since the team space last updated"
	}
	return ""
}

// confirmable: a paired machine whose sharing a read can confirm.
func confirmable(c *protocol.PairingContactView) bool {
	if c == nil || c.UnpairedAt != nil {
		return false
	}
	return c.State != "unpaired"
}

// staleRoster: a team roster kept from before, and no fresh directory
// from the peer to supersede it.
func staleRoster(in PeerInputs, m Machine) bool {
	if m.Fresh {
		return false
	}
	return in.Inbox == nil || !in.Inbox.Fresh
}

// agentsOf prefers a space's live word on reach; else the directory the
// peer sent.
func agentsOf(in PeerInputs, m Machine, listed bool) []rosterAgent {
	if in.Contact != nil && liveReach(m, listed) {
		return m.Agents
	}
	return directoryAgents(in, "yes")
}

// liveReach: a fresh roster lists the machine and says whether its agents
// can be reached.
func liveReach(m Machine, listed bool) bool {
	if !listed || !m.Fresh {
		return false
	}
	return slices.ContainsFunc(m.Agents, func(a rosterAgent) bool { return a.Reach != "" })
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
	out := uniqueAgents(list)
	labels := map[string]int{}
	for _, a := range out {
		labels[atName(a.Name)]++
	}
	literal := map[string]bool{}
	for _, a := range out {
		literal[a.Name] = labels[atName(a.Name)] > 1
	}
	maps.DeleteFunc(literal, func(_ string, v bool) bool { return !v })
	return out, literal
}

// uniqueAgents is one entry per exact ID; repeated entries that disagree
// on reach become unknown.
func uniqueAgents(list []rosterAgent) []rosterAgent {
	out := []rosterAgent{}
	at := map[string]int{}
	for _, a := range list {
		i, seen := at[a.Name]
		switch {
		case !seen:
			at[a.Name] = len(out)
			out = append(out, a)
		case out[i].Reach != a.Reach || out[i].Why != a.Why:
			out[i] = rosterAgent{Name: a.Name, Reach: "unknown"}
		}
	}
	return out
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
	r := router{in: in, peerName: peerName, broker: broker, local: local}
	for _, m := range msgs[:min(3, len(msgs))] {
		text, tone := rowState(m, cl)
		out = append(out, Recent{ID: m.ID, Who: r.route(m), When: cl.at(&m.CreatedAt),
			Text: firstLine(m.Text), State: text, Tone: tone, Unread: unreadBy(m)})
	}
	return out
}

type unconfirmedState struct {
	text string
	warn bool
}

func (u unconfirmedState) tone() string {
	if u.warn {
		return "warn"
	}
	return "normal"
}

var unconfirmedStates = map[string]unconfirmedState{
	"queued":   {"Waiting", true},
	"expired":  {"Needs attention", true},
	"refused":  {"Needs attention", true},
	"not_sent": {"Kept here", false},
}

func rowState(m protocol.ContactMessageView, cl clock) (string, string) {
	if m.Direction == "out" {
		return sentState(m, cl)
	}
	switch {
	case len(m.LocalAgents) == 0:
		return "", "normal"
	case unreadBy(m):
		return "Unread", "warn"
	}
	return "Read", "normal"
}

// sentState is whether a message sent from here was delivered and read.
func sentState(m protocol.ContactMessageView, cl clock) (string, string) {
	if u, ok := unconfirmedStates[m.State]; ok {
		return u.text, u.tone()
	}
	switch {
	case len(m.AgentAcks) > 0:
		return "Read", "normal"
	case m.State == "read" && m.ReadAt != nil:
		return "Read " + cl.at(m.ReadAt), "normal"
	case m.State == "read":
		return "Read", "normal"
	}
	return "Delivered", "normal"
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

// router writes who wrote to whom.
type router struct {
	in       PeerInputs
	peerName string
	broker   []string
	local    Local
}

// route is who wrote to whom: an incoming message names the sending
// machine when its sender's ID is also an agent here.
func (r router) route(m protocol.ContactMessageView) string {
	if m.Direction != "in" {
		return sentBy(m, r.in, r.local) + " → " + sentTo(m)
	}
	from := m.From
	if from == "" {
		from = "Their operator"
	}
	place := ""
	if r.agentHere(m.From) {
		place = " at " + r.peerName
	}
	to := m.LocalAgents
	if len(to) == 0 {
		to = m.To
	}
	if m.Room != "" {
		return from + place + " → #" + m.Room // a post in a room here, or a copy of one there
	}
	return from + place + " → " + localNames(to, r.in, r.local)
}

// sentTo is who a message sent from here was for: a room there for a post
// to it (#753), and for a copy of a post in a room here, whom it went to.
func sentTo(m protocol.ContactMessageView) string {
	switch {
	case m.Room == "":
		return theirNames(m.To)
	case len(m.To) == 0 && !toPerson(m):
		return "#" + m.Room
	}
	return theirNames(m.To) + " in #" + m.Room
}

// agentHere: an agent on this Mac has the ID.
func (r router) agentHere(id string) bool {
	if r.local.AgentLabels[id] != "" || slices.Contains(r.broker, id) {
		return true
	}
	return slices.ContainsFunc(r.in.Clients, func(c Client) bool { return c.Agent == id })
}

func sentBy(m protocol.ContactMessageView, in PeerInputs, local Local) string {
	if m.From == "" {
		return "You"
	}
	label := appLabel(m.From, in, local)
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

func localNames(names []string, in PeerInputs, local Local) string {
	if len(names) == 0 {
		return "you"
	}
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = appLabel(n, in, local)
	}
	return strings.Join(out, ", ")
}

// toPerson: a copy of a room post that went to the machine's person.
func toPerson(m protocol.ContactMessageView) bool {
	return m.Person != nil && m.Person.To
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
