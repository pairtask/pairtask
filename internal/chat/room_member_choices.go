package chat

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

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
	for _, id := range m.ourChoices(roomChange{action: action, room: room}) {
		if mentionID.MatchString(id) && !typed["@"+id] {
			ours = append(ours, "@"+id+"@"+hereScope)
		}
	}
	return append(withPrefix(ours, l.current), m.remoteChoices(room, action, l)...)
}

// ourChoices are the agents here an action can name: remove the room's
// members, add everyone else.
func (m *Model) ourChoices(ch roomChange) []string {
	if ch.action == "remove" {
		return m.sortedMembers(ch.room)
	}
	return slices.DeleteFunc(m.agentCandidates(""), m.memberOf(ch.room))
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

// bareMember: the word the line ends in is a whole agent name without its
// machine, so Enter takes it as it is and completes it to no other agent.
func (m *Model) bareMember(line argument) bool {
	l, _ := splitArgLine(string(line))
	ch, ok := memberLine(l)
	id := bareName(l.current)
	if !ok || id == "" {
		return false
	}
	return m.isHere(ch, id) || len(m.namesakesElsewhere(ch, id)) > 0
}

// bareName is the agent an @agent word names; "" when it names a machine
// too, or no agent.
func bareName(word string) string {
	id, tag := strings.CutPrefix(word, "@")
	if !tag || strings.Contains(id, "@") {
		return ""
	}
	return id
}

// isHere: this machine has an agent of that name for the change: one in
// the room, or, to add, one connected or seen in the loaded conversation.
func (m *Model) isHere(ch roomChange, id string) bool {
	if m.memberOf(ch.room)(id) {
		return true
	}
	return ch.action == "add" && slices.Contains(m.agentCandidates(id), id)
}

// namesakesElsewhere are the paired machines' agents of that name, in
// full: those the change can name, and those in the room already.
func (m *Model) namesakesElsewhere(ch roomChange, id string) []string {
	known := m.remoteChoiceMap(ch)
	maps.Copy(known, m.labelled(remoteAgents(m.roomInfo(ch.room).RemoteMembers)))
	var out []string
	for choice := range known {
		if strings.HasPrefix(choice, "@"+id+"@") {
			out = append(out, choice)
		}
	}
	slices.Sort(out)
	return out
}

// memberProblem is why a /rooms add or remove line isn't sent as typed: it
// names an agent without its machine that nobody here has and a paired
// machine does. The line stays, to be corrected. "" for any other line.
func (m *Model) memberProblem(line argument) string {
	l, _ := splitArgLine(string(line) + " ")
	ch, ok := memberLine(l)
	if !ok {
		return ""
	}
	for _, word := range roomFirst(l.words)[2:] {
		id := bareName(word)
		if id == "" || m.isHere(ch, id) {
			continue
		}
		if others := m.namesakesElsewhere(ch, id); len(others) > 0 {
			return "no " + safe(id) + " here, nobody " + memberDone[ch.action] + " · did you mean " + safe(strings.Join(others, " or ")) + "?"
		}
	}
	return ""
}

// memberDone is what a member change did, once it is done.
var memberDone = map[string]string{"add": "added", "remove": "removed"}

// guessElsewhere is what Enter says when it would take a paired machine's
// agent that only the typing brought up, no arrow: it then fills the line
// and waits for a second Enter, since a room is opened to another machine
// on purpose only. "" when Enter may take the row at once.
func (m *Model) guessElsewhere() string {
	p := m.compose.openPicker(PickerArgument)
	l, _ := splitArgLine(m.compose.cmd.input.Value())
	ch, ok := memberLine(l)
	if !ok || p.moved {
		return ""
	}
	req, _ := m.memberRequest(ch, p.items[p.selected])
	if req.ContactKey == "" {
		return ""
	}
	return safe(req.AgentID) + " is on " + m.machineOf(req) + " · Enter again to " + ch.action
}

// memberName is whom a member change names, with the machine.
func (m *Model) memberName(req protocol.Message) string {
	return safe(req.AgentID) + "@" + m.machineOf(req)
}

// machineOf is what the chat calls the machine a member change names: here
// for ours, a paired one's title, with its short ID where the title alone
// would read as ours or as another machine's.
func (m *Model) machineOf(req protocol.Message) string {
	if req.ContactKey == "" {
		return safe(cmp.Or(req.Workspace, hereScope))
	}
	a := remoteAgent{label: m.contactTitle(contactKey(req.ContactKey)), contact: req.ContactKey}
	return safe(a.barLabel(m.withNamesakes(labelOwners([]remoteAgent{a}))))
}

// memberLineResult is what became of one /rooms add or remove line: whom it
// added or removed so far, and what was refused. Each member is its own
// request, so a line can succeed in part, and says both.
type memberLineResult struct {
	done   string // added or removed
	names  []string
	errors []string
}

// made is the line's result once name is in or out too.
func (r *memberLineResult) made(name string) string {
	r.names = append(r.names, name)
	return r.String()
}

// refused is the line's result once a member was refused for reason; for a
// request that is no member's (nil), the reason alone.
func (r *memberLineResult) refused(reason string) string {
	if r == nil {
		return reason
	}
	r.errors = append(r.errors, reason)
	return r.String()
}

func (r *memberLineResult) String() string {
	parts := slices.Clone(r.errors)
	if len(r.names) > 0 {
		parts = append([]string{r.done + " " + strings.Join(r.names, ", ")}, parts...)
	}
	return strings.Join(parts, " · ")
}

// sendMembers sends a line's member changes, their answers told as one.
func (m *Model) sendMembers(ch roomChange, reqs []protocol.Message) tea.Cmd {
	line := &memberLineResult{done: memberDone[ch.action]}
	cmds := make([]tea.Cmd, 0, len(reqs))
	for _, req := range reqs {
		cmds = append(cmds, m.request(kindRoom, req, m.memberName(req)))
		id := "q" + strconv.Itoa(m.nextReq)
		if sent, ok := m.pending[id]; ok {
			sent.line = line
			m.pending[id] = sent
		}
	}
	return tea.Batch(cmds...)
}
