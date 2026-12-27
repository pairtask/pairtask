package chat

import (
	"slices"

	"github.com/pairtask/pairtask/internal/protocol"
)

// The names a paired machine goes by. A screen shows one of them; whatever
// this operator types or pastes may be any. The chat turns a name into the
// machine's key against its last listing, so what is sent never depends on
// a name someone else can change.

// contactNames are all of c's names: this operator's own rename, the one
// its Pairbook gave it, the one it signed, and the one it paired under.
func contactNames(c protocol.PairingContactView) machineNames {
	names := machineNames{c.LocalName, c.GivenName, c.MachineName, shownName(c.Name)}
	return slices.DeleteFunc(names, func(name string) bool { return name == "" })
}

// shownNames are contactNames and what stands in on a screen for a machine
// that has none: its address or short key, and its short ID (#673).
func shownNames(c protocol.PairingContactView) machineNames {
	names := append(contactNames(c), contactDisplay(c))
	if unnamed(c) {
		names = append(names, machineName(c))
	}
	return names
}

// calls: typed is one of the names, as it is shown or as a tag writes it.
func (n machineNames) calls(typed string) bool {
	return slices.Contains(n, typed) || n.include(typed)
}

// byKey: typed is key, and whether that settles it. A whole key names its
// machine alone: no machine is found by a name that reads like one, even
// when the key's own machine isn't listed. Nothing typed names none.
func byKey(key, typed string) (is, settled bool) {
	if key == typed {
		return true, true
	}
	return false, typed == "" || fullKey(typed)
}

// machinesCalled are the keys of the paired machines a tag's scope names, by
// anything a screen shows them by. A full key names its machine alone,
// listed or not, and a machine unpaired here no longer answers to a name.
func (m *Model) machinesCalled(scope string) []string {
	if _, ok := m.contact(scope); ok || fullKey(scope) {
		return []string{scope}
	}
	var keys []string
	for _, c := range m.contactsNow() {
		if !unpairedHere(c) && shownNames(c).calls(scope) {
			keys = append(keys, c.IdentityKey)
		}
	}
	return keys
}

// machineCalled is the one machine a tag's scope names, "" for none or
// several.
func (m *Model) machineCalled(scope string) string {
	return onlyOne(m.machinesCalled(scope))
}

// onlyOne is the one key of keys, "" for none or several.
func onlyOne(keys []string) string {
	if len(keys) != 1 {
		return ""
	}
	return keys[0]
}

// sharedName is why a tag's scope can't be used: it names several paired
// machines, so none of them is picked.
func (m *Model) sharedName(scope string) string {
	return severalMachines(scope, m.machinesCalled(scope))
}

// severalMachines is the refusal of a scope that names all of keys, "" for
// one or none.
func severalMachines(scope string, keys []string) string {
	if len(keys) < 2 {
		return ""
	}
	return safe(scope) + " names more than one paired machine; pick it from the list, or use its full key"
}

// withNamesakes are a list's label owners and, for each label, every other
// paired machine that answers to it: such a label is no name to offer.
func (m *Model) withNamesakes(owners map[string]map[string]bool) map[string]map[string]bool {
	for label, keys := range owners {
		for _, key := range m.machinesCalled(label) {
			keys[key] = true
		}
	}
	return owners
}
