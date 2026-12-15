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

// prefixOf reads a draft's leading mentions as the selected tab takes
// them: in a room also a member on a paired machine.
func (m *Model) prefixOf(draft string) prefix {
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

// remoteTags are the selected room's remote members as the @ picker
// offers them, agent@machine, sorted; none outside a room.
func (m *Model) remoteTags() []string {
	agents := remoteAgents(m.roomInfo(m.conv.selected.room).RemoteMembers)
	owners := labelOwners(agents)
	tags := make([]string, 0, len(agents))
	for _, a := range agents {
		tags = append(tags, a.agent+"@"+a.where(owners))
	}
	slices.Sort(tags)
	return tags
}

// wireTag is the selected room's remote member a tag names, as the
// broker reads it, AGENT@KEY: by the word the picker offers it under, or
// by its machine's whole key. "" when it names none.
func (m *Model) wireTag(tag string) string {
	agents := remoteAgents(m.roomInfo(m.conv.selected.room).RemoteMembers)
	owners := labelOwners(agents)
	t := parseTag(tag)
	for _, a := range agents {
		if a.agent == t.name && (t.scope == a.where(owners) || t.scope == a.contact) {
			return a.agent + "@" + a.contact
		}
	}
	return ""
}

// wireTags are a room draft's mentions as sent: remote members by their
// machine's key, the rest as typed.
func (m *Model) wireTags(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if wire := m.wireTag(id); wire != "" {
			id = wire
		}
		out = append(out, id)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// roomTagProblem is why id can't be tagged in the selected room or
// group, "" when it can: members are who it holds, and a room also takes
// its remote members.
func (m *Model) roomTagProblem(members []string, id string) string {
	if slices.Contains(members, id) || m.wireTag(id) != "" {
		return ""
	}
	where := m.conv.selected.label()
	if key := m.conv.selected; key.isRoom() && parseTag(id).qualified() {
		return safe(id) + " isn't in " + where + "; add it with /rooms " + safe(key.room) + " add @" + safe(id)
	}
	return safe(id) + " isn't in " + where
}

// shownTag is a room's mention as it reads: a remote member by the word
// the picker offers it under, and a machine no longer in the room by its
// short key, never the whole one.
func (m *Model) shownTag(room, id string) string {
	t := parseTag(id)
	if room == "" || !t.qualified() {
		return id
	}
	agents := remoteAgents(m.roomInfo(room).RemoteMembers)
	owners := labelOwners(agents)
	for _, a := range agents {
		if a.agent == t.name && a.contact == t.scope {
			return a.agent + "@" + shortWhere(a.where(owners))
		}
	}
	return t.name + "@" + shortWhere(t.scope)
}

// shortWhere is a machine as a mention shows it: a key by its short form.
func shortWhere(where string) string {
	if fullKey(where) {
		return protocol.ShortKey(where)
	}
	return where
}

// addressedIn is addressedNote for a room's mentions, each as it reads.
func (m *Model) addressedIn(room string, ids []string) string {
	shown := make([]string, len(ids))
	for i, id := range ids {
		shown[i] = m.shownTag(room, id)
	}
	return addressedNote(shown)
}
