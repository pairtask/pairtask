package chat

import (
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Tagging a paired machine's agent in a room (#622). A room's remote
// members are tagged as @agent@machine, the words /rooms ROOM add offers.
// What is sent names the machine by its key, as the broker reads a tag,
// and never by a label it would have to resolve again.

// roomToken: a leading mention a room's draft takes, an agent here or
// AGENT@MACHINE.
func roomToken(token string) bool {
	if mentionID.MatchString(token) {
		return true
	}
	t := parseTag(token)
	return t.qualified() && !strings.Contains(t.scope, "@")
}

// parseLeading is parsePrefix with what counts as a mention given.
func parseLeading(draft string, mention func(string) bool) prefix {
	rest := strings.TrimLeft(draft, " \t")
	if strings.HasPrefix(rest, `\@`) {
		return prefix{body: rest[1:], escaped: true}
	}
	var p prefix
	for strings.HasPrefix(rest, "@") {
		end := strings.IndexAny(rest, " \t\n")
		if end < 0 {
			end = len(rest)
		}
		token := rest[1:end]
		if !mention(token) {
			p.partial = rest[:end]
			break
		}
		p.tokens = append(p.tokens, token)
		rest = strings.TrimLeft(rest[end:], " \t")
	}
	p.body = rest
	return p
}

// draftPrefix reads the draft's leading mentions as the selected tab
// takes them: in a room also a member on a paired machine.
func (m *Model) draftPrefix() prefix {
	draft := m.compose.editor.Value()
	if m.conv.selected.isRoom() {
		return parseLeading(draft, roomToken)
	}
	return parsePrefix(draft)
}

// remoteAgents are a room's remote members, each with its machine's label.
func remoteAgents(members []protocol.RoomRemoteMember) []remoteAgent {
	agents := make([]remoteAgent, 0, len(members))
	for _, r := range members {
		agents = append(agents, remoteAgent{r.Agent, r.Workspace, r.Contact})
	}
	return agents
}

// roomGuests are a room's remote members and the machines their labels
// name, for the words that tag them.
type roomGuests struct {
	agents []remoteAgent
	owners map[string]map[string]bool
	// called are the paired machines a scope names by any of their names.
	called func(scope string) []string
	// cut: the listing left some guests out (#659).
	cut bool
}

// guests are the remote members of the room whose tab key is; none for
// any other tab.
func (m *Model) guests(key viewKey) roomGuests {
	r := m.roomInfo(key.room)
	agents := remoteAgents(r.RemoteMembers)
	return roomGuests{agents, m.withNamesakes(labelOwners(agents)), m.machinesCalled, listingCut(r)}
}

// listingCut: the room's listing left guests out. A broker before #659
// gives no total; then a full listing may be cut.
func listingCut(r protocol.RoomInfo) bool {
	if r.RemoteMembersTotal == 0 {
		return len(r.RemoteMembers) >= protocol.ListedRoomMembers
	}
	return r.RemoteMembersTruncated
}

// tags are the guests as the @ picker offers them, agent@machine, sorted.
func (g roomGuests) tags() []string {
	tags := make([]string, 0, len(g.agents))
	for _, a := range g.agents {
		tags = append(tags, a.agent+"@"+a.machineWord(g.owners))
	}
	slices.Sort(tags)
	return tags
}

// named is the guest a tag names: by the word the picker offers it under,
// by its machine's whole key, or by another name of that machine.
func (g roomGuests) named(t tagWord) (remoteAgent, bool) {
	contact := onlyOne(g.machines(t.scope))
	i := slices.IndexFunc(g.agents, func(a remoteAgent) bool { return a.agent == t.name && a.contact == contact })
	if contact == "" || i < 0 {
		return remoteAgent{}, false
	}
	return g.agents[i], true
}

// machines are the keys a scope names: the paired machines it calls and
// the guests' machines the room lists under it. Either list may be cut, so
// a name is shared as soon as both together show two. A full key names its
// machine alone, whatever another is called.
func (g roomGuests) machines(scope string) []string {
	if fullKey(scope) {
		return []string{scope}
	}
	keys := slices.Clone(g.called(scope))
	for _, a := range g.agents {
		if (machineNames{a.label}).calls(scope) {
			keys = appendOnce(keys, a.contact)
		}
	}
	return keys
}

// wire is the guest a tag names as the broker reads it, AGENT@KEY; ""
// when it names none. One the listing may have left out goes by its
// machine's key too, and the broker decides whether it is in the room.
func (g roomGuests) wire(t tagWord) string {
	if a, ok := g.named(t); ok {
		return a.agent + "@" + a.contact
	}
	if contact := onlyOne(g.machines(t.scope)); contact != "" {
		return t.name + "@" + contact
	}
	return ""
}

// takes: the tag names a guest, or may name one the listing left out:
// then the broker decides.
func (g roomGuests) takes(t tagWord) bool {
	if _, ok := g.named(t); ok {
		return true
	}
	return t.qualified() && g.cut
}

// shown is a stored mention as it reads: a guest by the word the picker
// offers it under, and a machine no longer in the room by what was
// stored; a key by its short form, never the whole one.
func (g roomGuests) shown(t tagWord) string {
	if !t.qualified() {
		return t.word
	}
	where := t.scope
	if a, ok := g.named(t); ok {
		where = a.machineWord(g.owners)
	}
	if fullKey(where) {
		where = protocol.ShortKey(where)
	}
	return t.name + "@" + where
}

// wireTags are a room draft's mentions as sent: remote members by their
// machine's key, the rest as typed.
func (m *Model) wireTags(ids []string) []string {
	g := m.guests(m.conv.selected)
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if wire := g.wire(parseTag(id)); wire != "" {
			id = wire
		}
		out = append(out, id)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// roomTagProblem is why a tag can't be used in the selected room or
// group, "" when it can: members are who it holds, and a room also takes
// its remote members.
func (m *Model) roomTagProblem(members []string, t tagWord) string {
	key := m.conv.selected
	if slices.Contains(members, t.word) || m.guests(key).takes(t) {
		return ""
	}
	problem := safe(t.word) + " isn't in " + key.label()
	if key.isRoom() && t.qualified() {
		problem += "; add it with /rooms " + safe(key.room) + " add @" + safe(t.word)
	}
	return problem
}

// addressedIn is addressedNote for the mentions of a message in the room
// whose tab key is, each as it reads; outside a room, as stored.
func (m *Model) addressedIn(key viewKey, ids []string) string {
	if !key.isRoom() {
		return addressedNote(ids)
	}
	g := m.guests(key)
	shown := make([]string, len(ids))
	for i, id := range ids {
		shown[i] = g.shown(parseTag(id))
	}
	return addressedNote(shown)
}
