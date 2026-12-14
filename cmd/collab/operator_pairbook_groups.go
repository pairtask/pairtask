package main

import (
	"context"
	"errors"
	"fmt"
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
		b.WriteString(g.Name + ": #" + g.Room + ", hosted by " + hostName(g) + askLine(g))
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
	switch {
	case a == nil && !g.Connected:
		return ". Connect to that workspace before asking to join."
	case a == nil:
		return ". To ask to join: ask " + g.Name + " AGENT..."
	case a.Outcome == "accepted":
		return ". Joined with " + atAgents(a.Added) + "."
	case a.Outcome == "declined":
		return ". The host declined your request for " + atAgents(a.Agents) + "."
	case a.Outcome == "ended":
		return ". The host ended your membership."
	case a.State == "withdrawn":
		return ". You withdrew your request."
	case a.Reason != "":
		return ". Your request was not taken: " + askRefusal(a.Reason)
	case a.NeedsUpdate:
		return ". Your request for " + atAgents(a.Agents) + " waits: that workspace's Pairtask needs to update first."
	case a.Waiting:
		return ". Your request for " + atAgents(a.Agents) + " hasn't reached the host yet."
	}
	return ". Your request for " + atAgents(a.Agents) + " waits for the host to admit it."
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

func atAgents(agents []string) string {
	if len(agents) == 0 {
		return "no agents"
	}
	return "@" + strings.Join(agents, ", @")
}

// requestLine is one request held as host, and how to answer it.
func requestLine(g protocol.SpaceGroupRoom, r protocol.SpaceGroupRequest) string {
	who := r.Name
	if who == "" {
		who = shortWorkspace(r.Contact)
	}
	switch {
	case r.Outcome == "accepted":
		return who + ": admitted with " + atAgents(r.Added) + "."
	case r.Outcome != "":
		return who + ": " + r.Outcome + "."
	case r.State == "withdrawn":
		return who + ": withdrew its request."
	}
	line := who + " asks to add " + atAgents(r.Agents)
	switch r.Roster {
	case protocol.GroupRosterNotMember:
		return line + ", but its person is no longer in this group. To decline: decline " + g.Name + " " + shortWorkspace(r.Contact)
	case protocol.GroupRosterUnknown:
		line += " (the member list can't be checked right now)"
	}
	return line + ". To admit: admit " + g.Name + " " + shortWorkspace(r.Contact) + "; to decline: decline " + g.Name + " " + shortWorkspace(r.Contact)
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

// groupWords is a group command's GROUP and the words after it.
func groupWords(a pairbookArgs, usage string, min, max int) (string, []string, error) {
	if n := len(a.words) - 1; n < min || (max >= 0 && n > max) {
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
	did := "Asked " + hostName(g) + " to add " + atAgents(agents) + " to #" + g.Room + ". Nothing joins until its operator admits the request."
	return s.groupOp(ctx, a, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupAsk, Group: g.Group, Agents: agents}, did)
}

func pairbookWithdraw(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	named, _, err := groupWords(a, "withdraw GROUP", 0, 0)
	if err != nil {
		return nil, err
	}
	g, err := s.group(ctx, a, named)
	if err != nil {
		return nil, err
	}
	did := "Withdrew your request for " + g.Name + ". An agent the host already admitted stays in the room until the host removes it or you stop sharing it."
	return s.groupOp(ctx, a, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupWithdraw, Group: g.Group}, did)
}

func pairbookAdmit(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	return pairbookDecide(ctx, s, a, protocol.GroupDecisionAccept, "admit GROUP WORKSPACE [AGENT...]")
}

func pairbookDecline(ctx context.Context, s *pairbookSession, a pairbookArgs) (any, error) {
	return pairbookDecide(ctx, s, a, protocol.GroupDecisionDecline, "decline GROUP WORKSPACE")
}

// pairbookDecide answers the one open request a workspace made for a
// group's room hosted here, exactly as it is listed now.
func pairbookDecide(ctx context.Context, s *pairbookSession, a pairbookArgs, decision, usage string) (any, error) {
	max := -1
	if decision == protocol.GroupDecisionDecline {
		max = 1
	}
	named, rest, err := groupWords(a, usage, 1, max)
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
		RequestSeq: req.RequestSeq, Decision: decision}
	did := "Declined the request. Nobody was added."
	if decision == protocol.GroupDecisionAccept {
		for _, w := range rest[1:] {
			r.Agents = append(r.Agents, strings.TrimPrefix(w, "@"))
		}
		added := r.Agents
		if len(added) == 0 {
			added = req.Agents
		}
		did = "Added " + atAgents(added) + " to #" + g.Room + "."
	}
	return s.groupOp(ctx, a, r, did)
}

// openRequest is the undecided request of the workspace the person named,
// by what this workspace calls it or by the start of its key.
func openRequest(g protocol.SpaceGroupRoom, named string) (protocol.SpaceGroupRequest, error) {
	var found []protocol.SpaceGroupRequest
	for _, r := range g.Requests {
		if r.Outcome != "" || r.State != "asked" {
			continue
		}
		if r.Name == named || (len(named) >= 4 && strings.HasPrefix(strings.TrimPrefix(r.Contact, "sha256:"), named)) {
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
