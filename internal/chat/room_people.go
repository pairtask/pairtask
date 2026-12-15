package chat

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/protocol"
)

// People in rooms (#643) in the chat. Here: /rooms ROOM add-person MACHINE
// adds that paired machine's person to a room here, apart from its
// agents, and remove-person takes it out. There: in a paired machine's
// tab, /rooms post ROOM TEXT posts to that machine's room ROOM as you, and
// /rooms leave ROOM leaves it; /rooms leave ROOM @agent takes one of your
// agents out instead. A machine is named by its label, or by its key
// where any other machine has the same label or it isn't one word.

const (
	actionAddPerson    = "add-person"
	actionRemovePerson = "remove-person"
	actionLeave        = "leave"
	actionPost         = "post"
)

// personAction: the word adds or removes a person.
func personAction(w string) bool { return w == actionAddPerson || w == actionRemovePerson }

// personChoiceMap is what /rooms ROOM add-person or remove-person can
// name: each machine's word and its key. remove-person offers the room's
// people; add-person the paired machines whose person isn't in it.
func (m *Model) personChoiceMap(room, action string) map[string]string {
	people := m.roomInfo(room).People
	owners := labelOwners(append(peopleMachines(people), m.pairedMachines()...))
	if action == actionRemovePerson {
		return machineWords(peopleMachines(people), owners)
	}
	return machineWords(m.machinesOutside(people), owners)
}

// pairedMachines are every paired machine, with its label.
func (m *Model) pairedMachines() []remoteAgent {
	return m.machinesOutside(nil)
}

// peopleMachines are the people's machines.
func peopleMachines(people []protocol.RoomPerson) []remoteAgent {
	machines := make([]remoteAgent, 0, len(people))
	for _, p := range people {
		machines = append(machines, remoteAgent{label: p.Workspace, contact: p.Contact})
	}
	return machines
}

// machinesOutside are the paired machines whose person isn't one of people.
func (m *Model) machinesOutside(people []protocol.RoomPerson) []remoteAgent {
	var machines []remoteAgent
	for _, c := range m.contactsNow() {
		in := slices.ContainsFunc(people, func(p protocol.RoomPerson) bool { return p.Contact == c.IdentityKey })
		if !in {
			machines = append(machines, remoteAgent{label: pickLabel(c), contact: c.IdentityKey})
		}
	}
	return machines
}

// machineWords names each machine by its label, or by its key where
// owners give the label to another machine too, or it isn't one plain
// word.
func machineWords(machines []remoteAgent, owners map[string]map[string]bool) map[string]string {
	out := map[string]string{}
	for _, a := range machines {
		out[a.where(owners)] = a.contact
	}
	return out
}

// personContact is the machine a word names: a full key as typed, which
// no label can stand for, else an offered choice; "" for neither.
func personContact(choices map[string]string, word string) string {
	if fullKey(word) {
		return word
	}
	return choices[word]
}

// fullKey: word is a machine's whole key.
func fullKey(word string) bool {
	return protocol.ValidateContactRequest(protocol.Message{ContactOp: protocol.ContactOpList, ContactKey: word}) == nil
}

// roomPeopleCommand runs add-person or remove-person ROOM MACHINE …: every
// machine is read first, so one unknown sends none.
func (m *Model) roomPeopleCommand(fields []string) tea.Cmd {
	action, room := fields[0], fields[1]
	op := protocol.RoomOpAddPerson
	if action == actionRemovePerson {
		op = protocol.RoomOpRemovePerson
	}
	choices := m.personChoiceMap(room, action)
	reqs := make([]tea.Cmd, 0, len(fields)-2)
	for _, w := range fields[2:] {
		contact := personContact(choices, w)
		if contact == "" {
			m.status = safe(w) + ": no paired machine by that name or key " + personScope(action)
			return nil
		}
		reqs = append(reqs, m.request(kindRoom, protocol.Message{Type: protocol.TypeOperatorRoom, RoomOp: op, Room: room, ContactKey: contact}))
	}
	m.status = action + " in #" + safe(room) + "…"
	return tea.Batch(reqs...)
}

// personScope says where a machine word is looked for.
func personScope(action string) string {
	if action == actionRemovePerson {
		return "among this room's people"
	}
	return "to add"
}

// leaveHostedCommand is /rooms leave ROOM [@agent …] in a paired
// machine's tab: you leave its room ROOM, or the agents named do.
func (m *Model) leaveHostedCommand(fields []string) tea.Cmd {
	key := m.conv.selected
	if !key.isContact() {
		m.status = "open the tab of the machine whose room you leave, then /rooms leave ROOM"
		return nil
	}
	room := fields[1]
	req := protocol.Message{Type: protocol.TypeOperatorRoom, RoomOp: protocol.RoomOpLeaveHosted, Room: room, ContactKey: key.contact}
	if len(fields) == 2 {
		req.RoomPerson = true
		m.status = "leaving #" + safe(room) + "…"
		return m.request(kindRoom, req)
	}
	cmds := make([]tea.Cmd, 0, len(fields)-2)
	for _, a := range fields[2:] {
		r := req
		r.AgentID = strings.TrimPrefix(a, "@")
		cmds = append(cmds, m.request(kindRoom, r))
	}
	m.status = "taking " + safe(strings.Join(fields[2:], ", ")) + " out of #" + safe(room) + "…"
	return tea.Batch(cmds...)
}

// hostedRooms are the rooms of the contact's that copies for you came
// from in the current pairing, sorted.
func (m *Model) hostedRooms(contact string) []string {
	t := m.contacts.threads[contact]
	if t == nil {
		return nil
	}
	epoch := m.contactEpoch(contact)
	rooms := map[string]bool{}
	for _, v := range t.rows {
		if personCopyIn(v, epoch) {
			rooms[v.Room] = true
		}
	}
	return slices.Sorted(maps.Keys(rooms))
}

// personCopyIn: v is a copy of a room there for you, in pairing epoch,
// which is known: a pairing that carries people (v18) always names one.
func personCopyIn(v protocol.ContactMessageView, epoch int64) bool {
	forYou := v.Direction == "in" && v.Person != nil && v.Person.To
	return forYou && epoch > 0 && v.PairingEpoch == epoch
}

// contactEpoch is the contact's current pairing, 0 before one is known.
func (m *Model) contactEpoch(contact string) int64 {
	for _, c := range m.contactsNow() {
		if c.IdentityKey == contact {
			return c.PairingEpoch
		}
	}
	return 0
}

// roomPostCommand is /rooms post ROOM TEXT in a paired machine's tab:
// TEXT goes to that machine's room ROOM as you, in the pairing shown,
// for a room copies for you came from.
func (m *Model) roomPostCommand(fields []string) tea.Cmd {
	key := m.conv.selected
	room, text := fields[1], strings.Join(fields[2:], " ")
	switch {
	case !key.isContact():
		m.status = "open the tab of the machine whose room it is, then /rooms post ROOM TEXT"
		return nil
	case !slices.Contains(m.hostedRooms(key.contact), room):
		m.status = "no copies from #" + safe(room) + " came here for you from this machine; its host adds you first"
		return nil
	case m.contacts.send != nil:
		m.status = "the previous message to a workspace is still being sent"
		return nil
	}
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpRoomPost, ContactKey: key.contact,
		ContactEpoch: m.contactEpoch(key.contact), MessageID: uuid.NewString(), Room: room, ContactText: text}
	m.contacts.send = &contactOp{msg: msg}
	m.status = "posting to #" + safe(room) + " on that machine, as you…"
	return m.request(kindContactSend, msg, key.contact, msg.MessageID)
}

// roomNote is where a contact's room message belongs, shown after its
// head: the room there, and who wrote a relayed one.
func roomNote(v protocol.ContactMessageView) string {
	if v.Room == "" {
		return ""
	}
	note := " · #" + v.Room
	if a := v.Author; a != nil {
		who := a.Agent + "@" + a.Label
		if a.Agent == "" {
			who = a.Label + " (person)"
		}
		note += " · by " + who
	}
	return mutedStyle.Render(safe(note))
}

// peopleText is a room's paired machines' people (#643): "" for none.
// A name another machine also has is followed by the start of its key.
func (m *Model) peopleText(r protocol.RoomInfo) string {
	if len(r.People) == 0 {
		return ""
	}
	owners := labelOwners(append(peopleMachines(r.People), m.pairedMachines()...))
	names := make([]string, 0, len(r.People))
	for _, p := range r.People {
		names = append(names, personName(p, owners))
	}
	text := "  · people: " + safe(strings.Join(names, ", "))
	if r.PeopleTruncated {
		text += fmt.Sprintf(" (+%d more)", r.PeopleTotal-len(r.People))
	}
	return text
}

// personName names a person by its machine's name, with the start of
// its key where owners give that name to another machine too; by the
// start of its key alone without a name.
func personName(p protocol.RoomPerson, owners map[string]map[string]bool) string {
	short := p.Contact[:min(len(p.Contact), 15)]
	switch {
	case p.Workspace == "":
		return short
	case len(owners[p.Workspace]) > 1:
		return p.Workspace + " (" + short + "…)"
	}
	return p.Workspace
}
