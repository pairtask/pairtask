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
func (m *Model) remoteChoiceMap(room, action string) map[string]string {
	if action == "remove" {
		return memberChoices(m.roomInfo(room).RemoteMembers)
	}
	return m.sharedChoices(m.roomInfo(room).RemoteMembers)
}

// remoteAgent is one agent of a paired machine, with the machine's label.
type remoteAgent struct{ agent, label, contact string }

// memberChoices are a room's remote members.
func memberChoices(members []protocol.RoomRemoteMember) map[string]string {
	agents := make([]remoteAgent, 0, len(members))
	for _, r := range members {
		agents = append(agents, remoteAgent{r.Agent, r.Workspace, r.Contact})
	}
	return labelled(agents)
}

// sharedChoices are the agents paired machines share here, less members.
func (m *Model) sharedChoices(members []protocol.RoomRemoteMember) map[string]string {
	var agents []remoteAgent
	for _, c := range m.contactsNow() {
		t := m.contacts.threads[c.IdentityKey]
		if t == nil {
			continue
		}
		for _, a := range t.directory {
			if !isMember(members, c.IdentityKey, a) {
				agents = append(agents, remoteAgent{a, pickLabel(c), c.IdentityKey})
			}
		}
	}
	return labelled(agents)
}

func isMember(members []protocol.RoomRemoteMember, contact, agent string) bool {
	return slices.ContainsFunc(members, func(r protocol.RoomRemoteMember) bool { return r.Contact == contact && r.Agent == agent })
}

// labelled names each agent @agent@label, or by the machine's key where
// its label is shared with another machine, empty, or more than one word.
func labelled(agents []remoteAgent) map[string]string {
	owners := map[string]map[string]bool{}
	for _, a := range agents {
		if owners[a.label] == nil {
			owners[a.label] = map[string]bool{}
		}
		owners[a.label][a.contact] = true
	}
	out := map[string]string{}
	for _, a := range agents {
		where := a.label
		if len(owners[a.label]) > 1 || where == "" || strings.ContainsAny(where, " \t@") {
			where = a.contact
		}
		out["@"+a.agent+"@"+where] = a.contact
	}
	return out
}

// pickedContact is the machine a member word names, for a room change:
// the one the picker offered it for, while the label still means that
// machine; for a word typed by hand, the one machine it names now. ok is
// false when the label moved since it was offered. "" leaves the word to
// the broker.
func (m *Model) pickedContact(room, action, word string) (contact string, ok bool) {
	now := m.remoteChoiceMap(room, action)[word]
	picked, offered := m.roomPicks[word]
	if !offered {
		return now, true
	}
	return picked, now == picked || (now == "" && m.stillLabelled(picked, word))
}

// stillLabelled: the machine is still called what word says. A member
// just added or removed leaves the choice lists, but its label stands.
func (m *Model) stillLabelled(contact, word string) bool {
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
