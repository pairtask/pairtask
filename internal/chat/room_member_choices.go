package chat

import (
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// The members a /rooms add or remove line names. An agent is always one on
// one machine: the menu offers ours as @agent@here and a paired machine's
// as @agent@machine, and @agent alone is ours. Two machines can both have
// a claude-1, so a name alone never becomes the other machine's.

// memberChoices are the agents the member word being typed can name, ours
// first; none after a finished member until an @ asks for more, so Enter
// runs the line as it stands. l is verb first.
func (m *Model) memberChoices(l argLine) []string {
	action, room, named := l.words[0], l.words[1], l.words[2:]
	if l.current == "" && len(named) > 0 {
		return nil
	}
	typed := map[string]bool{}
	for _, w := range named {
		typed[strings.TrimSuffix(w, "@"+hereScope)] = true
	}
	var ours []string
	for _, id := range m.ourChoices(action, room) {
		if mentionID.MatchString(id) && !typed["@"+id] {
			ours = append(ours, "@"+id+"@"+hereScope)
		}
	}
	return append(withPrefix(ours, l.current), m.remoteChoices(room, action, l)...)
}

// ourChoices are the agents here an action can name: remove the room's
// members, add everyone else.
func (m *Model) ourChoices(action, room string) []string {
	if action == "remove" {
		return m.sortedMembers(room)
	}
	return slices.DeleteFunc(m.agentCandidates(""), m.memberOf(room))
}

// memberLine is the change a /rooms add or remove line asks for; ok is
// false for any other line.
func memberLine(l argLine) (ch roomChange, ok bool) {
	words := roomFirst(l.words)
	if l.name != "rooms" || len(words) < 2 {
		return roomChange{}, false
	}
	op, ok := map[string]string{"add": protocol.RoomOpAdd, "remove": protocol.RoomOpRemove}[words[0]]
	return roomChange{op: op, action: words[0], room: words[1]}, ok
}

// bareMember: the word being typed is a whole agent name without its
// machine, so Enter takes it as it is and completes it to no other agent.
func (m *Model) bareMember(l argLine) bool {
	ch, ok := memberLine(l)
	id, tag := strings.CutPrefix(l.current, "@")
	if !ok || !tag || strings.Contains(id, "@") {
		return false
	}
	return m.isHere(ch, id) || len(m.namesakesElsewhere(ch, id)) > 0
}

// isHere: this machine has an agent of that name, connected or in the room.
func (m *Model) isHere(ch roomChange, id string) bool {
	return m.memberOf(ch.room)(id) || slices.Contains(m.localAgents(""), id)
}

// namesakesElsewhere are the paired machines' agents of that name the change can
// name, in full.
func (m *Model) namesakesElsewhere(ch roomChange, id string) []string {
	var out []string
	for choice := range m.remoteChoiceMap(ch) {
		if strings.HasPrefix(choice, "@"+id+"@") {
			out = append(out, choice)
		}
	}
	slices.Sort(out)
	return out
}

// onlyElsewhere is why a name without its machine isn't sent: no agent
// here has it, and one on a paired machine does. "" when it can be sent.
func (m *Model) onlyElsewhere(ch roomChange, word string) string {
	id := strings.TrimPrefix(word, "@")
	if strings.Contains(id, "@") || m.isHere(ch, id) {
		return ""
	}
	others := m.namesakesElsewhere(ch, id)
	if len(others) == 0 {
		return ""
	}
	return "no " + safe(id) + " here; did you mean " + safe(strings.Join(others, " or ")) + "?"
}
