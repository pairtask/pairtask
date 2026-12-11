package chat

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A space tab writes to agents (#557, the operator 2026-12-07: "1 tab per
// space", "@builder@daniyar", "just like today in the paired chat"). Each
// tag names an agent on one of the space's machines, @agent@machine, or
// one here, @agent@here; a send goes to each tagged machine over the
// pairing that machine already has with this one. The machine part names
// exactly one machine of this space's current roster, by its full key
// always, by its first four hex when no other machine starts so, and by
// its name when that name is a valid tag, isn't "here" and no other
// machine of the space has it. Nothing outside the space is ever reached.

// spaceMachine is one other machine of the space, as the roster lists it.
type spaceMachine struct {
	key, name, label string
	given            bool         // name is the one the space's Pairbook gave it
	own              machineNames // the names it has without that one
	agents           []string
	reach            map[string]protocol.SpaceAgent
	online           bool
}

// spaceMachines are the open space tab's other machines, in roster order,
// or why the roster isn't one to send by.
func (m *Model) spaceMachines() ([]spaceMachine, string) {
	id := m.conv.selected.spaceID
	t, ok := m.spaceTab(id)
	s := &m.spaceTabs
	switch {
	case !m.spaceTabsReady():
		return nil, "this broker doesn't serve space tabs now"
	case !ok || t.status.State != "active":
		return nil, "this space isn't active here"
	case s.rosterFor != id || s.rosterError != "":
		return nil, "the space's machines aren't loaded yet"
	}
	return m.otherMachines(s.people), ""
}

// currentSpaceMachines are the space's machines to send by: as
// spaceMachines, and only while no read of them or of the pairings is
// under way.
func (m *Model) currentSpaceMachines() ([]spaceMachine, string) {
	machines, problem := m.spaceMachines()
	if problem == "" && !m.spaceReadsCurrent() {
		return nil, refreshing
	}
	return machines, problem
}

// otherMachines flattens the roster to its machines, this one left out.
func (m *Model) otherMachines(people []protocol.SpacePerson) []spaceMachine {
	self := ""
	if snap := m.pairing.snapshot; snap != nil {
		self = snap.SelfIdentity
	}
	var out []spaceMachine
	for _, p := range people {
		for _, w := range p.Workspaces {
			if w.Workspace == self {
				continue
			}
			out = append(out, m.spaceMachineView(w))
		}
	}
	return out
}

func spaceAgentNames(agents []protocol.SpaceAgent) []string {
	out := make([]string, 0, len(agents))
	for _, a := range agents {
		out = append(out, a.Name)
	}
	return out
}

// spaceMachineName is the name a space shows a machine by, without its
// key: this operator's own rename (here only), else the name this space's
// Pairbook gave it, the one it signed as the contact knows it, the one the
// space lists, or the one it paired under. A name another space's Pairbook
// gave it isn't this one's to show.
func (m *Model) spaceMachineName(w protocol.SpaceWorkspace) string {
	c, _ := m.contact(w.Workspace)
	return cmp.Or(c.LocalName, w.GivenName, c.MachineName, w.Name, shownName(c.Name))
}

// qualifier is how a tag names machine i: its name, else its first four
// hex, else its full key: the first that, read back, names machine i and
// no other.
func qualifier(machines []spaceMachine, i int) string {
	mc := machines[i]
	for _, token := range []string{mc.name, tagName(mc.name), key4(mc.key)} {
		if validTagName(token) && namesOnly(machines, token, mc.key) {
			return token
		}
	}
	return mc.key
}

// namesOnly: token resolves to the machine with key, and no other.
func namesOnly(machines []spaceMachine, token, key string) bool {
	mc, problem := machineFor(machines, token)
	return problem == "" && mc.key == key
}

// validTagName: a name a tag can carry as its scope, other than "here".
func validTagName(name string) bool {
	switch name {
	case "", hereScope:
		return false
	}
	return mentionID.MatchString(name)
}

func key4(key string) string {
	hex := protocol.KeyDigest(key)
	return hex[:min(len(hex), 4)]
}

// machineFor is the one machine a tag's scope names, or why none is. A
// full key names its machine outright; otherwise every machine whose name
// or first four hex is the scope counts, and only one may.
func machineFor(machines []spaceMachine, scope string) (spaceMachine, string) {
	if i := slices.IndexFunc(machines, func(o spaceMachine) bool { return o.key == scope }); i >= 0 {
		return machines[i], ""
	}
	var found []spaceMachine
	for _, o := range machines {
		if o.answersTo(scope) {
			found = append(found, o)
		}
	}
	if len(found) == 1 {
		found = append(found, found[0].rivals(machines, scope)...)
	}
	switch len(found) {
	case 1:
		return found[0], ""
	case 0:
		return spaceMachine{}, "no machine " + safe(scope) + " in this space"
	}
	return spaceMachine{}, ambiguity(found, scope)
}

// answersTo: the machine's name, its name as a tag (tagName) or its first
// four hex is scope.
func (o spaceMachine) answersTo(scope string) bool {
	return machineNames{o.name}.include(scope) || key4(o.key) == scope
}

// tagGap is a run of characters a tag can't hold; tagQuotes are dropped
// rather than leaving a gap.
var (
	tagGap    = regexp.MustCompile(`[^A-Za-z0-9_.]+`)
	tagQuotes = strings.NewReplacer("'", "", "’", "", `"`, "")
)

// tagName is a machine's name as one word a tag can carry, so an address
// reads @agent@ChunFans-Mac, not @agent@6e15 (Siamion, 2026-12-10):
// apostrophes and quotes go, every other run of characters a tag can't
// hold becomes one "-". "" when nothing typeable is left.
func tagName(name string) string {
	t := strings.Trim(tagGap.ReplaceAllString(tagQuotes.Replace(name), "-"), "-")
	if !validTagName(t) {
		return ""
	}
	return t
}

// ambiguity says which machines a scope can't tell apart.
func ambiguity(found []spaceMachine, scope string) string {
	if !slices.ContainsFunc(found, func(o spaceMachine) bool { return o.name != scope }) {
		return "two machines in this space are called " + safe(scope) + "; name one by its key"
	}
	return "more than one machine here answers to " + safe(scope) + "; name it by its full key"
}

// canSend: this machine may message key now, by the last whole listing
// that could be read: confirmed on both sides, and paused or unpaired by
// neither. The picker and a typed tag both ask this.
func (m *Model) canSend(key string) bool {
	if m.pairing.refreshErr != "" {
		return false
	}
	c, ok := m.contact(key)
	return ok && sendableContact(c)
}

func sendableContact(c protocol.PairingContactView) bool {
	switch {
	case !c.Confirmed, unpairedHere(c), pausedHere(c), peerStates[c.PeerState] != "":
		return false
	}
	return true
}

// spaceCandidates are a space tab's @ picker choices: each agent of each
// machine this one can message, and that machine's operator, then ours.
func (m *Model) spaceCandidates(fragment string) []string {
	machines, problem := m.currentSpaceMachines()
	if problem != "" {
		return withPrefix(m.homeTags(), fragment)
	}
	var tags []string
	for i, mc := range machines {
		if !m.canSend(mc.key) {
			continue
		}
		q := qualifier(machines, i)
		for _, a := range taggable(mc.reachableAgents()) {
			tags = append(tags, a+"@"+q)
		}
		tags = append(tags, protocol.OperatorID+"@"+q)
	}
	named := m.finishedTags()
	tags = slices.DeleteFunc(append(tags, m.homeTags()...), func(tag string) bool { return slices.Contains(named, tag) })
	return withPrefix(tags, fragment)
}

// spacePickNote follows a space picker row: the machine's label for one
// of theirs, or which side a tag names.
func (m *Model) spacePickNote(item string) string {
	t := parseTag(item)
	switch {
	case !t.scoped && t.operator():
		return mutedStyle.Render("  your operator")
	case t.scope == hereScope:
		return mutedStyle.Render("  your agent")
	}
	machines, _ := m.spaceMachines()
	if mc, problem := machineFor(machines, t.scope); problem == "" {
		return mutedStyle.Render("  " + safe(mc.label))
	}
	return ""
}

// spaceTarget is one machine a draft goes to, and to whom there.
type spaceTarget struct {
	machine       spaceMachine
	to            []string
	theirOperator bool
}

// spaceAddress is a space draft resolved: the machines in the order the
// draft first names them, ours it also tags, and the text.
type spaceAddress struct {
	targets      []*spaceTarget
	here         []string
	operatorHere bool
	text         string
	problem      string
}

// resolveSpaceDraft resolves the open space tab's draft against the
// current roster, refusing anything it can't send.
func (m *Model) resolveSpaceDraft(draft string) spaceAddress {
	raw := contactAddress(draft)
	a := spaceAddress{text: raw.text}
	machines, problem := m.currentSpaceMachines()
	if problem != "" {
		a.problem = problem
		return a
	}
	for _, word := range raw.to {
		if a = m.placeSpaceWord(a, machines, parseTag(word)); a.problem != "" {
			return a
		}
	}
	a.problem = m.spaceAddressProblem(a)
	return a
}

// placeSpaceWord puts one leading @word where it belongs.
func (m *Model) placeSpaceWord(a spaceAddress, machines []spaceMachine, t tagWord) spaceAddress {
	switch {
	case !t.scoped && t.operator():
		a.operatorHere = true
	case !t.scoped:
		a.problem = "@" + safe(t.word) + ": say which machine, @" + safe(t.word) + "@machine"
	case t.scope == hereScope:
		home := m.placeHome(address{here: a.here, operatorHere: a.operatorHere}, t)
		a.here, a.operatorHere, a.problem = home.here, home.operatorHere, home.problem
	default:
		return m.placeThereInSpace(a, machines, t)
	}
	return a
}

// placeThereInSpace tags an agent or the operator of one of the space's
// machines, which this one must be able to message now.
func (m *Model) placeThereInSpace(a spaceAddress, machines []spaceMachine, t tagWord) spaceAddress {
	mc, problem := m.tagTarget(machines, t)
	if problem != "" {
		a.problem = "@" + safe(t.word) + ": " + problem
		return a
	}
	target := a.target(mc)
	if t.operator() {
		target.theirOperator = true
	} else {
		target.to = appendOnce(target.to, t.name)
	}
	return a
}

// tagTarget is the machine a tag writes to, or why it can't: none of
// the space's, one this side can't message now, or an agent it doesn't list.
func (m *Model) tagTarget(machines []spaceMachine, t tagWord) (spaceMachine, string) {
	mc, problem := m.taggedMachine(machines, t)
	reachProblem := mc.agentProblem(t.name)
	switch {
	case problem != "":
		return mc, problem
	case !t.operator() && reachProblem != "":
		return mc, safe(t.name) + ": " + reachProblem
	case !m.canSend(mc.key):
		return mc, safe(mc.label) + ": " + cmp.Or(m.machineReach(mc.key), "not reachable from here")
	case !lists(mc, t):
		return mc, safe(t.name) + " isn't an agent " + safe(mc.label) + " lists in this space"
	}
	return mc, ""
}

// lists: the tag names mc's operator, or an agent mc lists in the space.
func lists(mc spaceMachine, t tagWord) bool {
	if t.operator() {
		return true
	}
	return slices.Contains(mc.agents, t.name)
}

// target is the draft's target for mc, added in first-named order.
func (a *spaceAddress) target(mc spaceMachine) *spaceTarget {
	for _, t := range a.targets {
		if t.machine.key == mc.key {
			return t
		}
	}
	t := &spaceTarget{machine: mc}
	a.targets = append(a.targets, t)
	return t
}

// spaceAddressProblem is why a resolved draft still can't go, or "".
func (m *Model) spaceAddressProblem(a spaceAddress) string {
	switch {
	case len(a.targets) == 0:
		return "tag who gets it: @agent@machine (type @ to pick)"
	case strings.TrimSpace(a.text) == "":
		return "message is empty"
	case a.homeTagged() && !m.pairedMentions():
		return "tagging your agents or operator here is unsupported by this broker; upgrade it"
	}
	return a.mixedTarget()
}

// homeTagged: the draft tags ours too.
func (a spaceAddress) homeTagged() bool { return len(a.here) > 0 || a.operatorHere }

// mixedTarget is why a machine is tagged for both its operator and its
// agents, or "".
func (a spaceAddress) mixedTarget() string {
	for _, t := range a.targets {
		if t.mixed() {
			return "a message to " + safe(t.machine.label) + " goes to its operator or to its agents, not both"
		}
	}
	return ""
}

func (t *spaceTarget) mixed() bool { return t.theirOperator && len(t.to) > 0 }

// spaceHint is a space tab's composer line: who the draft goes to, or why
// it can't go yet.
func (m *Model) spaceHint() string {
	if m.compose.draftEmpty() {
		return m.emptySpaceHint()
	}
	a := m.resolveSpaceDraft(m.compose.editor.Value())
	if a.problem != "" {
		return "✗ " + a.problem
	}
	parts := make([]string, 0, len(a.targets))
	for _, t := range a.targets {
		parts = append(parts, "⇄ "+safe(t.machine.label)+": "+safe(t.who()))
	}
	return "to " + strings.Join(parts, " · ")
}

// emptySpaceHint is the line before anything is typed.
func (m *Model) emptySpaceHint() string {
	if _, problem := m.currentSpaceMachines(); problem != "" {
		return "✗ " + problem
	}
	return "type @ to pick agents in " + safe(m.spaceTitle(m.conv.selected.spaceID))
}

// who is whom the target gets the message to there.
func (t *spaceTarget) who() string {
	if len(t.to) == 0 {
		return "its operator"
	}
	return strings.Join(t.to, ", ")
}
