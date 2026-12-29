package chat

import (
	"cmp"
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Paired machines' agents in the /rooms menu (#643). A choice reads
// @agent@label; the chat keeps which machine each label meant, so what is
// sent names that machine by its key and never by a label the broker
// would have to resolve again.

// remoteChoiceMap is what /rooms ROOM add or remove can name of other
// machines' agents: each @agent@label and the machine's key. remove
// offers the room's remote members; add the agents each paired machine
// shares here and that aren't members yet.
func (m *Model) remoteChoiceMap(ch roomChange) map[string]string {
	members := m.roomInfo(ch.room).RemoteMembers
	if ch.action == "remove" {
		return m.labelled(remoteAgents(members))
	}
	return m.sharedChoices(members)
}

// roomChange is one member change a /rooms line asks for: the broker's
// operation, the word that asked for it (add or remove) and the room.
type roomChange struct{ op, action, room string }

// remoteAgent is one agent of a paired machine, with the machine's label.
type remoteAgent struct{ agent, label, contact string }

// sharedChoices are the agents paired machines share here, less members.
func (m *Model) sharedChoices(members []protocol.RoomRemoteMember) map[string]string {
	var agents []remoteAgent
	for _, c := range m.contactsNow() {
		agents = append(agents, m.sharedBy(c, members)...)
	}
	return m.labelled(agents)
}

// sharedBy are the agents c shares here that aren't members yet.
func (m *Model) sharedBy(c protocol.PairingContactView, members []protocol.RoomRemoteMember) []remoteAgent {
	t := m.contacts.threads[c.IdentityKey]
	if t == nil {
		return nil
	}
	var out []remoteAgent
	for _, a := range t.directory {
		ra := remoteAgent{a, pickLabel(c), c.IdentityKey}
		if !ra.in(members) {
			out = append(out, ra)
		}
	}
	return out
}

// in: a is one of the members.
func (a remoteAgent) in(members []protocol.RoomRemoteMember) bool {
	return slices.ContainsFunc(members, func(r protocol.RoomRemoteMember) bool { return r.Contact == a.contact && r.Agent == a.agent })
}

// labelled names each agent @agent@label, or by the machine's key where
// its label names another machine too, is empty, or is more than one word.
func (m *Model) labelled(agents []remoteAgent) map[string]string {
	owners := m.withNamesakes(labelOwners(agents))
	out := map[string]string{}
	for _, a := range agents {
		out["@"+a.agent+"@"+a.machineWord(owners)] = a.contact
	}
	return out
}

// labelOwners are the machines each label is used for.
func labelOwners(agents []remoteAgent) map[string]map[string]bool {
	owners := map[string]map[string]bool{}
	for _, a := range agents {
		if owners[a.label] == nil {
			owners[a.label] = map[string]bool{}
		}
		owners[a.label][a.contact] = true
	}
	return owners
}

// where names a's machine in a choice: its label, unless another machine
// shares it, it isn't one plain word or it reads as ours; then its key.
func (a remoteAgent) where(owners map[string]map[string]bool) string {
	if len(owners[a.label]) > 1 {
		return a.contact
	}
	if !tellsMachine(a.label) {
		return a.contact
	}
	return a.label
}

// tellsMachine: a label is one plain word, and not the one for ours.
func tellsMachine(label string) bool {
	return label != "" && label != hereScope && !strings.ContainsAny(label, " \t@")
}

// pickedContact is the machine a member word names, for a room change:
// the one the picker offered it for, while the label still means that
// machine; for a word typed by hand, the one machine it names now. ok is
// false when the label moved since it was offered. "" leaves the word to
// the broker.
func (m *Model) pickedContact(ch roomChange, word string) (contact string, ok bool) {
	now := m.remoteChoiceMap(ch)[word]
	picked, offered := m.roomPicks[word]
	if !offered || now == picked {
		return cmp.Or(now, picked), true
	}
	return picked, now == "" && m.stillLabelled(roomPick{word, picked})
}

// roomPick is a choice the picker offered and the machine it meant.
type roomPick struct{ word, contact string }

// stillLabelled: the pick's machine is still called what its word says. A
// member just added or removed leaves the choice lists, but its label
// stands.
func (m *Model) stillLabelled(p roomPick) bool {
	word, contact := p.word, p.contact
	i := strings.LastIndex(word, "@")
	if i < 1 {
		return false
	}
	where := word[i+1:]
	if where == contact {
		return true
	}
	for _, c := range m.contactsNow() {
		if c.IdentityKey == contact {
			return pickLabel(c) == where
		}
	}
	return false
}

// contactsNow are the paired machines of the last pairing snapshot, none
// before one is read.
func (m *Model) contactsNow() []protocol.PairingContactView {
	if m.pairing.snapshot == nil {
		return nil
	}
	return m.pairing.snapshot.Contacts
}

// pickLabel is what a choice calls a paired machine: this operator's own
// name for it, else its own; the key stands in where it is no one word.
func pickLabel(c protocol.PairingContactView) string {
	return cmp.Or(c.LocalName, ownName(c))
}

// barLabel names a's machine on a room's bar: its label, with the machine's
// short ID where another machine shares the label or it reads as ours, or
// the ID alone when it has none.
func (a remoteAgent) barLabel(owners map[string]map[string]bool) string {
	switch {
	case a.label == "":
		return machineShortID(a.contact)
	case a.label == hereScope || len(owners[a.label]) > 1:
		return a.label + " (" + machineShortID(a.contact) + ")"
	}
	return a.label
}
