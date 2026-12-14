// Package groupcmd is the group room commands (#628) as the operator types
// them: `pairtask space groups|host|…` and the same verbs in a chat's space
// tab, on the sandbox and on a Mac. One parser and one wording for both.
package groupcmd

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Group rooms (#628): the rooms members' workspaces host for a space's
// groups. Every step is one explicit command. Hosting a room adds nobody
// to it; its host adds members, and an agent added can leave. Asking to
// join and admitting were retired (#643).

// Caller sends one space request to the broker and returns its result, or
// the broker's refusal as an error.
type Caller func(ctx context.Context, r protocol.SpaceRequest) (*protocol.SpaceResult, error)

// Session is one command: the space it acts on, by its full ID, the words
// after the verb, and how to reach the broker.
type Session struct {
	Call  Caller
	Space string
	Words []string
}

// verbs are the commands by name.
var verbs = map[string]func(context.Context, Session) (List, error){
	"groups": groups,
	"host":   host,
	"unhost": unhost,
}

// roomsWords are the chat's /rooms words that replaced the commands
// (#643), where the word differs from the command's name.
var roomsWords = map[string]string{"host": "offer", "unhost": "unoffer"}

// RoomsWord is the /rooms word that replaced verb.
func RoomsWord(verb string) string {
	if w, ok := roomsWords[verb]; ok {
		return w
	}
	return verb
}

// Verbs is the commands' names, sorted.
func Verbs() []string { return slices.Sorted(maps.Keys(verbs)) }

// Is: verb is a group room command.
func Is(verb string) bool { return verbs[verb] != nil }

// Run carries out verb and returns the groups as they stand after it.
func Run(ctx context.Context, verb string, s Session) (List, error) {
	run, ok := verbs[verb]
	if !ok {
		return List{}, errors.New("not a group room command: " + verb)
	}
	return run(ctx, s)
}

// List is a space's groups as the person sees them: text through String,
// or as it is for JSON.
type List struct {
	Space  string                    `json:"space"`
	Groups []protocol.SpaceGroupRoom `json:"groups"`
	// Unread: the change was made, but the list couldn't be read after it.
	Unread string `json:"unread,omitempty"`
	did    string
}

func (l List) String() string {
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

// groupLine is one group: its room, and for one hosted here who is in it.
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
		b.WriteString(g.Name + ": #" + g.Room + ", hosted by " + hostName(g) + ". Its host adds members; an agent added can leave.")
	}
	if g.MembersUnread {
		b.WriteString("\n  Who is in the room from other workspaces couldn't be read; see the room's own member list.")
	}
	for _, m := range g.Members {
		b.WriteString("\n  " + membersLine(g, m))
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

// agentText is agents as a sentence names them.
type agentText string

func atAgents(agents []string) agentText {
	if len(agents) == 0 {
		return "no agents"
	}
	return agentText("@" + strings.Join(agents, ", @"))
}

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

// op runs one group op and returns the list as it stands after it.
func (s Session) op(ctx context.Context, r protocol.SpaceRequest, did string) (List, error) {
	r.Space = s.Space
	res, err := s.Call(ctx, r)
	if err != nil {
		return List{}, err
	}
	if res == nil {
		return List{}, errors.New("the broker answered without a result")
	}
	return List{Space: s.Space, Groups: res.GroupRooms, Unread: res.GroupRoomsUnread, did: did}, nil
}

func groups(ctx context.Context, s Session) (List, error) {
	if len(s.Words) != 0 {
		return List{}, errors.New("takes no argument")
	}
	return s.op(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupRooms}, "")
}

// group finds the group the person named, by its name or its ID, in the
// list as it stands now.
func (s Session) group(ctx context.Context, named string) (protocol.SpaceGroupRoom, error) {
	l, err := s.op(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupRooms}, "")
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
func (s Session) groupWords(usage string, min, max int) (string, []string, error) {
	n := len(s.Words) - 1
	if n < min {
		return "", nil, errors.New("usage: " + usage)
	}
	if max >= 0 && n > max {
		return "", nil, errors.New("usage: " + usage)
	}
	return s.Words[0], s.Words[1:], nil
}

func host(ctx context.Context, s Session) (List, error) {
	named, rest, err := s.groupWords("host GROUP ROOM", 1, 1)
	if err != nil {
		return List{}, err
	}
	g, err := s.group(ctx, named)
	if err != nil {
		return List{}, err
	}
	room := strings.TrimPrefix(rest[0], "#")
	did := "This workspace now hosts #" + room + " for " + g.Name + ". Nobody was added to it: add members with /rooms " + room + " add."
	return s.op(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupClaim, Group: g.Group, Room: room}, did)
}

func unhost(ctx context.Context, s Session) (List, error) {
	named, _, err := s.groupWords("unhost GROUP", 0, 0)
	if err != nil {
		return List{}, err
	}
	g, err := s.group(ctx, named)
	if err != nil {
		return List{}, err
	}
	did := "This workspace is no longer listed as the host of a room for " + g.Name + ". The room, its members and its history stay."
	return s.op(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupRelease, Group: g.Group}, did)
}
