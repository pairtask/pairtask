package chat

import (
	"maps"
	"slices"
	"strings"
)

// A space's machines can be renamed by its Pairbook while a draft is open.
// A picked tag stays on the machine it was picked as, and a Pairbook's
// name for one machine never takes the messages of another called that.

// spacePicks are a space draft's picked tags, as typed without their @,
// each with its machine's key.
type spacePicks map[string]string

// pinPick keeps the machine a space tab's picked tag names.
func (m *Model) pinPick(t tagWord) {
	machines, problem := m.spaceMachines()
	if problem != "" {
		return
	}
	mc, problem := machineFor(machines, t.scope)
	if problem != "" {
		return
	}
	if m.compose.picked == nil {
		m.compose.picked = spacePicks{}
	}
	m.compose.picked[t.word] = mc.key
}

// dropPicks forgets the picks whose tag left the draft: typed again, it
// is read afresh.
func (m *Model) dropPicks() {
	words := strings.Fields(m.compose.editor.Value())
	maps.DeleteFunc(m.compose.picked, func(word, _ string) bool { return !slices.Contains(words, "@"+word) })
}

// taggedMachine is the machine a tag names: the one it was picked as, or
// for a typed tag the one its scope names now.
func (m *Model) taggedMachine(machines []spaceMachine, t tagWord) (spaceMachine, string) {
	key, picked := m.compose.picked[t.word]
	if !picked {
		return machineFor(machines, t.scope)
	}
	if i := slices.IndexFunc(machines, func(o spaceMachine) bool { return o.key == key }); i >= 0 {
		return machines[i], ""
	}
	return spaceMachine{}, "the machine picked as " + safe(t.scope) + " isn't in this space now"
}

// rivals are the machines whose own name is scope, when a Pairbook gave
// that name to mc: whoever names machines there can't take one's messages
// by calling another by its name.
func (mc spaceMachine) rivals(machines []spaceMachine, scope string) []spaceMachine {
	if !mc.given || !(machineNames{mc.name}).include(scope) {
		return nil
	}
	var out []spaceMachine
	for _, o := range machines {
		if o.key != mc.key && o.own.include(scope) {
			out = append(out, o)
		}
	}
	return out
}

// machineNames are names one machine goes by.
type machineNames []string

// include: scope, as a tag writes it, is one of the names.
func (n machineNames) include(scope string) bool {
	return validTagName(scope) && slices.ContainsFunc(n, func(name string) bool { return scope == name || scope == tagName(name) })
}
