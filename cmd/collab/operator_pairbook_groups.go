package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Group rooms (#628): the rooms members' workspaces host for a space's
// groups. Every step is one explicit command. Hosting a room adds nobody
// to it; asking to join shares and connects nothing; a request admits
// nobody until the host's operator admits it.

func init() {
	pairbookCommands["groups"] = pairbookGroups
	pairbookCommands["host"] = pairbookHost
	pairbookCommands["unhost"] = pairbookUnhost
	pairbookCommands["ask"] = pairbookAsk
	pairbookCommands["withdraw"] = pairbookWithdraw
	pairbookCommands["admit"] = pairbookAdmit
	pairbookCommands["decline"] = pairbookDecline
}

// groupList is a space's groups as the person sees them.
type groupList struct {
	Space  string                    `json:"space"`
	Groups []protocol.SpaceGroupRoom `json:"groups"`
	// Unread: the change was made, but the list couldn't be read after it.
	Unread string `json:"unread,omitempty"`
	did    string
}

func (l groupList) String() string {
	var b strings.Builder
	if l.did != "" {
		b.WriteString(l.did + "\n")
	}
	if l.Unread != "" {
		b.WriteString("The list couldn't be read just now (" + l.Unread + "); the change stands.")
		return b.String()
	}
	if len(l.Groups) == 0 {
		b.WriteString("You are in no group of this space, by its current member list.")
		return b.String()
	}
	for i, g := range l.Groups {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(groupLine(g))
	}
	return b.String()
}

// groupLine is one group: its room, and the requests either way.
func groupLine(g protocol.SpaceGroupRoom) string {
	var b strings.Builder
	switch {
	case g.Drift != "":
		b.WriteString(g.Name + ": " + g.Drift)
	case g.Room == "":
		b.WriteString(g.Name + ": no room yet. To host one here: host " + g.Name + " ROOM")
	case g.Hosted:
		b.WriteString(g.Name + ": #" + g.Room + ", hosted here")
	default:
		b.WriteString(g.Name + ": #" + g.Room + ", hosted by " + hostName(g) + askLine(g) + withdrawHint(g))
	}
	if g.MembersUnread {
		b.WriteString("\n  Who is in the room from other workspaces couldn't be read; see the room's own member list.")
	}
	for _, m := range g.Members {
		b.WriteString("\n  " + membersLine(g, m))
	}
	for _, r := range g.Requests {
		b.WriteString("\n  " + requestLine(g, r))
	}
	return b.String()
}

func hostName(g protocol.SpaceGroupRoom) string {
	if g.HostName != "" {
		return g.HostName
	}
	return shortWorkspace(g.Host)
}

// shortWorkspace is a workspace key short enough to read and to type back.
func shortWorkspace(key string) string {
	digest := strings.TrimPrefix(key, "sha256:")
	if len(digest) > 12 {
		digest = digest[:12]
	}
	return digest
}

// askLine is where this workspace's own request to the host stands.
func askLine(g protocol.SpaceGroupRoom) string {
	a := g.Ask
	if a == nil {
		return noAskLine(g)
	}
	if line := askOutcome(*a); line != "" {
		return line
	}
	return askPending(*a)
}

// noAskLine is what to do next with no request made.
func noAskLine(g protocol.SpaceGroupRoom) string {
	if !g.Connected {
		return ". Connect to that workspace before asking to join."
	}
	return ". To ask to join: ask " + g.Name + " AGENT..."
}

// askOutcome is the host's answer to the request, or "" with none. An
// outcome is the host's answer to that request when it gave it: the host
// can remove an agent later without saying so here.
func askOutcome(a protocol.SpaceGroupAsk) string {
	switch a.Outcome {
	case "accepted":
		return ". The host admitted " + string(atAgents(a.Added)) + " on your request. It can have changed since; the room's own tab shows whether its posts still reach you."
	case "declined":
		return ". The host declined your request for " + string(atAgents(a.Agents)) + "."
	case "ended":
		return ". The host ended what it granted on your request."
	}
	return ""
}

// askPending is where a request with no answer stands.
func askPending(a protocol.SpaceGroupAsk) string {
	agents := string(atAgents(a.Agents))
	switch {
	case a.State == "withdrawn":
		return ". You withdrew your request."
	case a.Reason != "":
		return ". Your request was not taken: " + askRefusal(a.Reason)
	case a.NeedsUpdate:
		return ". Your request for " + agents + " waits: that workspace's Pairtask needs to update first."
	case a.Waiting:
		return ". Your request for " + agents + " hasn't reached the host yet."
	}
	return ". Your request for " + agents + " waits for the host to admit it."
}

// openAsk: a is a request still asked, with no answer and not dropped.
func openAsk(a *protocol.SpaceGroupAsk) bool {
	if a == nil || a.State != "asked" {
		return false
	}
	return a.Outcome == "" && a.Reason == ""
}

// withdrawHint says how to take an open request back, by the group's ID
// too: that works while the space can't be reached or after you left the
// group.
func withdrawHint(g protocol.SpaceGroupRoom) string {
	if !openAsk(g.Ask) {
		return ""
	}
	return "\n  To take it back: withdraw " + g.Name + " (or by its ID: withdraw " + g.Group + ")"
}

// askRefusal says why a host dropped a request, in words.
func askRefusal(reason string) string {
	switch reason {
	case "not_host":
		return "that workspace no longer hosts this room. Read the groups again."
	case "not_member":
		return "the space's member list doesn't put you both in this group."
	case "full":
		return "the host holds too many undecided requests from this workspace."
	}
	return reason + "."
}

// agentText is agents as a sentence names them.
type agentText string

func atAgents(agents []string) agentText {
	if len(agents) == 0 {
		return "no agents"
	}
	return agentText("@" + strings.Join(agents, ", @"))
}

// words is the agents as a command takes them, space separated.
func (a agentText) words() string { return strings.ReplaceAll(string(a), ", ", " ") }

// membersLine is one workspace's agents in the hosted room now. A
// workspace whose person left the group is pointed out for the host to
// check; nothing is removed for them.
func membersLine(g protocol.SpaceGroupRoom, m protocol.SpaceGroupMembers) string {
	who := m.Name
	if who == "" {
		who = shortWorkspace(m.Contact)
	}
	line := "In the room now from " + who + ": " + string(atAgents(m.Agents)) + "."
	switch {
	case m.SharingUnread:
		line += " Whether that workspace still shares them couldn't be read, so who gets the room's posts is unknown."
	case len(m.Unshared) > 0:
		line += " " + who + " no longer shares " + string(atAgents(m.Unshared)) + ", so the room's posts don't go to them."
	}
	if m.Roster != protocol.GroupRosterNotMember {
		return line
	}
	return line + " Its person is no longer in this group, by the space's member list. Check whether " + who +
		" should still have access; to remove an agent: pairtask operator room remove " + g.Room + " AGENT@" + shortWorkspace(m.Contact)
}

// requestLine is one request held as host, and how to answer it.
func requestLine(g protocol.SpaceGroupRoom, r protocol.SpaceGroupRequest) string {
	who := r.Name
	if who == "" {
		who = shortWorkspace(r.Contact)
	}
	switch {
	case r.Outcome == "accepted":
		// What was decided then. Who is in the room now is the members line.
		return who + ": you admitted " + string(atAgents(r.Added)) + " on its request."
	case r.Outcome != "":
		return who + ": " + r.Outcome + "."
	case r.State == "withdrawn":
		return who + ": withdrew its request."
	}
	line := who + " asks to add " + string(atAgents(r.Agents))
	switch r.Roster {
	case protocol.GroupRosterNotMember:
		return line + ", but its person is no longer in this group. To decline: decline " + g.Name + " " + shortWorkspace(r.Contact)
	case protocol.GroupRosterUnknown:
		line += " (the member list can't be checked right now)"
	}
	return line + ". To admit: admit " + g.Name + " " + shortWorkspace(r.Contact) + " " + atAgents(r.Agents).words() +
		"; to decline: decline " + g.Name + " " + shortWorkspace(r.Contact)
}

// groupOp runs one group op and returns the list as it stands after it.
func (s *pairbookSession) groupOp(ctx context.Context, a pairbookArgs, r protocol.SpaceRequest, did string) (groupList, error) {
	pin, err := s.pin(ctx, a.space)
	if err != nil {
		return groupList{}, err
	}
	r.Space = pin.Space
	res, err := s.space(ctx, r)
	if err != nil {
		return groupList{}, err
	}
	return groupList{Space: pin.Space, Groups: res.GroupRooms, Unread: res.GroupRoomsUnread, did: did}, nil
}

func pairbookGroups(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	if len(a.words) != 0 {
		return nil, errors.New("takes no argument")
	}
	return s.groupOp(ctx, a, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupRooms}, "")
}

// group finds the group the person named, by its name or its ID, in the
// list as it stands now.
func (s *pairbookSession) group(ctx context.Context, a pairbookArgs, named string) (protocol.SpaceGroupRoom, error) {
	l, err := s.groupOp(ctx, a, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupRooms}, "")
	if err != nil {
		return protocol.SpaceGroupRoom{}, err
	}
	var found []protocol.SpaceGroupRoom
	for _, g := range l.Groups {
		if g.Name == named || g.Group == named {
			found = append(found, g)
		}
	}
	switch len(found) {
	case 0:
		return protocol.SpaceGroupRoom{}, fmt.Errorf("you are in no group %q of this space; see: groups", named)
	case 1:
		return found[0], nil
	}
	return protocol.SpaceGroupRoom{}, fmt.Errorf("several groups are named %q; name one by its ID", named)
}

var spaceGroupID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// groupWords is a group command's GROUP and the words after it.
func groupWords(a pairbookArgs, usage string, min, max int) (string, []string, error) {
	n := len(a.words) - 1
	if n < min {
		return "", nil, errors.New("usage: " + usage)
	}
	if max >= 0 && n > max {
		return "", nil, errors.New("usage: " + usage)
	}
	return a.words[0], a.words[1:], nil
}

func pairbookHost(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	named, rest, err := groupWords(a, "host GROUP ROOM", 1, 1)
	if err != nil {
		return nil, err
	}
	g, err := s.group(ctx, a, named)
	if err != nil {
		return nil, err
	}
	room := strings.TrimPrefix(rest[0], "#")
	did := "This workspace now hosts #" + room + " for " + g.Name + ". Nobody was added to it: members ask to join, and you admit them."
	return s.groupOp(ctx, a, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupClaim, Group: g.Group, Room: room}, did)
}

func pairbookUnhost(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	named, _, err := groupWords(a, "unhost GROUP", 0, 0)
	if err != nil {
		return nil, err
	}
	g, err := s.group(ctx, a, named)
	if err != nil {
		return nil, err
	}
	did := "This workspace is no longer listed as the host of a room for " + g.Name + ". The room, its members and its history stay."
	return s.groupOp(ctx, a, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupRelease, Group: g.Group}, did)
}

func pairbookAsk(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	named, rest, err := groupWords(a, "ask GROUP AGENT...", 1, -1)
	if err != nil {
		return nil, err
	}
	g, err := s.group(ctx, a, named)
	if err != nil {
		return nil, err
	}
	agents := make([]string, len(rest))
	for i, w := range rest {
		agents[i] = strings.TrimPrefix(w, "@")
	}
	did := "Asked " + hostName(g) + " to add " + string(atAgents(agents)) + " to #" + g.Room + ". Nothing joins until its operator admits the request."
	if g.Room == "" || g.Hosted {
		return nil, errors.New("there is no room of another workspace to ask for in " + g.Name + "; see: groups")
	}
	// The request names the host, claim and room as just read: the broker
	// refuses it if they changed in between, so it never reaches a host
	// other than the one named here.
	r := protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupAsk, Group: g.Group, Contact: g.Host, Claim: g.Claim, Room: g.Room, Agents: agents}
	return s.groupOp(ctx, a, r, did)
}

func pairbookWithdraw(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	named, _, err := groupWords(a, "withdraw GROUP", 0, 0)
	if err != nil {
		return nil, err
	}
	// By its ID a request is withdrawn without reading the groups first:
	// that must work while the space can't be reached, and after this
	// person left the group.
	g := protocol.SpaceGroupRoom{Group: named, Name: "that group"}
	if !spaceGroupID.MatchString(named) {
		if g, err = s.group(ctx, a, named); err != nil {
			return nil, fmt.Errorf("%w (a request can also be withdrawn by the group's ID)", err)
		}
	}
	did := "Withdrew your request for " + g.Name + ". An agent the host already admitted stays in the room until the host removes it or you stop sharing it."
	return s.groupOp(ctx, a, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupWithdraw, Group: g.Group}, did)
}

func pairbookAdmit(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	return pairbookDecide(ctx, s, a, decideSpec{protocol.GroupDecisionAccept, "admit GROUP WORKSPACE AGENT... (name each agent to add, as the request lists them)", 2, -1})
}

func pairbookDecline(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	return pairbookDecide(ctx, s, a, decideSpec{protocol.GroupDecisionDecline, "decline GROUP WORKSPACE", 1, 1})
}

// decideSpec is a decision command: what it decides, its usage, and how
// many words it takes after GROUP. admit names every agent it adds: a
// request can change after it was read.
type decideSpec struct {
	decision, usage string
	min, max        int
}

// pairbookDecide answers the one open request a workspace made for a
// group's room hosted here, exactly as it is listed now.
func pairbookDecide(ctx context.Context, s *pairbookSession, a pairbookArgs, spec decideSpec) (any, error) {
	named, rest, err := groupWords(a, spec.usage, spec.min, spec.max)
	if err != nil {
		return nil, err
	}
	g, err := s.group(ctx, a, named)
	if err != nil {
		return nil, err
	}
	req, err := openRequest(g, rest[0])
	if err != nil {
		return nil, err
	}
	r := protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupDecide, Group: g.Group, Contact: req.Contact, Claim: req.Claim, Pairing: req.Pairing,
		RequestSeq: req.RequestSeq, Decision: spec.decision}
	did := "Declined the request. Nobody was added."
	if spec.decision == protocol.GroupDecisionAccept {
		for _, w := range rest[1:] {
			r.Agents = append(r.Agents, strings.TrimPrefix(w, "@"))
		}
		did = "Added " + string(atAgents(r.Agents)) + " to #" + g.Room + "."
	}
	return s.groupOp(ctx, a, r, did)
}

// openRequest is the undecided request of the workspace the person named,
// by what this workspace calls it or by the start of its key.
func openRequest(g protocol.SpaceGroupRoom, named string) (protocol.SpaceGroupRequest, error) {
	var found []protocol.SpaceGroupRequest
	for _, r := range g.Requests {
		if undecided(r) && requestFrom(r, named) {
			found = append(found, r)
		}
	}
	switch len(found) {
	case 0:
		return protocol.SpaceGroupRequest{}, fmt.Errorf("no open request from %q for %s; see: groups", named, g.Name)
	case 1:
		return found[0], nil
	}
	return protocol.SpaceGroupRequest{}, fmt.Errorf("several workspaces match %q; name one by the start of its key", named)
}

// undecided: r is still asked, with no answer.
func undecided(r protocol.SpaceGroupRequest) bool { return r.Outcome == "" && r.State == "asked" }

// requestFrom: named is what this workspace calls r's workspace, or at
// least four characters from the start of its key.
func requestFrom(r protocol.SpaceGroupRequest, named string) bool {
	if r.Name == named {
		return true
	}
	return len(named) >= 4 && strings.HasPrefix(strings.TrimPrefix(r.Contact, "sha256:"), named)
}
