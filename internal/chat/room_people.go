package chat

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/peer/messaging"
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
	// actionOpen opens a room by its exact name, for one named like a
	// /rooms word ("groups", "leave"), which the menu can't offer.
	actionOpen = "open"
)

// personAction: the word adds or removes a person.
func personAction(w string) bool { return w == actionAddPerson || w == actionRemovePerson }

// personLine is a person change a /rooms line asks for: add-person or
// remove-person, and the room.
type personLine struct{ action, room string }

// personChoiceMap is what /rooms ROOM add-person or remove-person can
// name: each machine's word and its key. remove-person offers the room's
// people; add-person the paired machines whose person isn't in it.
func (m *Model) personChoiceMap(pl personLine) map[string]string {
	people := m.roomInfo(pl.room).People
	owners := labelOwners(append(peopleMachines(people), m.pairedMachines()...))
	if pl.action == actionRemovePerson {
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
		out[a.machineWord(owners)] = a.contact
	}
	return out
}

// machineWord is where, except that a label shaped like a key names the
// machine by its own key, so no label can read as another machine's.
func (a remoteAgent) machineWord(owners map[string]map[string]bool) string {
	if fullKey(a.label) {
		return a.contact
	}
	return a.where(owners)
}

// personContact is the machine a word names: a full key as typed, which
// no label can stand for, else an offered choice; "" for neither.
func personContact(choices map[string]string, word string) string {
	if fullKey(word) {
		return word
	}
	return choices[word]
}

// pickedPerson is the machine a person word names for a room change: the
// one the picker offered it for, while the word still names that machine
// now; ok is false when the word moved to another machine since, or names
// none.
func (m *Model) pickedPerson(choices map[string]string, word string) (contact string, ok bool) {
	now := personContact(choices, word)
	if m.pickMoved(personPick{word, now}) {
		return "", false
	}
	return now, now != ""
}

// personPick is a machine word and the machine it names now.
type personPick struct{ word, now string }

// pickMoved: the picker offered the word for another machine than it
// names now; a full key never moves.
func (m *Model) pickMoved(p personPick) bool {
	picked, offered := m.roomPicks[p.word]
	return offered && !fullKey(p.word) && p.now != picked
}

// fullKey: word is a machine's whole key.
func fullKey(word string) bool {
	return protocol.ValidateContactRequest(protocol.Message{ContactOp: protocol.ContactOpList, ContactKey: word}) == nil
}

// roomPeopleCommand runs add-person or remove-person ROOM MACHINE …: every
// machine is read first, so one unknown sends none.
func (m *Model) roomPeopleCommand(fields []string) tea.Cmd {
	pl := personLine{action: fields[0], room: fields[1]}
	op := protocol.RoomOpAddPerson
	if pl.action == actionRemovePerson {
		op = protocol.RoomOpRemovePerson
	}
	choices := m.personChoiceMap(pl)
	// Every machine is read first: one unknown sends none.
	msgs := make([]protocol.Message, 0, len(fields)-2)
	for _, w := range fields[2:] {
		contact, ok := m.pickedPerson(choices, w)
		if !ok {
			m.status = safe(w) + ": no paired machine by that name or key " + pl.scope() + ", or its name changed since it was offered; pick it again"
			return nil
		}
		msgs = append(msgs, protocol.Message{Type: protocol.TypeOperatorRoom, RoomOp: op, Room: pl.room, ContactKey: contact})
	}
	cmds := make([]tea.Cmd, 0, len(msgs))
	for _, msg := range msgs {
		cmds = append(cmds, m.request(kindRoom, msg))
	}
	m.status = pl.action + " in #" + safe(pl.room) + "…"
	return tea.Batch(cmds...)
}

// scope says where a machine word is looked for.
func (pl personLine) scope() string {
	if pl.action == actionRemovePerson {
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
	if m.endedTab(key) {
		m.status = endedTabRefusal
		return nil
	}
	if key.agentsOnly {
		m.status = "this tab only lists members · open the machine's ⇄ tab to change agent memberships"
		return nil
	}
	room := fields[1]
	req := protocol.Message{Type: protocol.TypeOperatorRoom, RoomOp: protocol.RoomOpLeaveHosted, Room: room, ContactKey: key.contact}
	if len(fields) == 2 {
		shown, ok := m.shownMembership(key, room)
		if !ok {
			m.status = "you aren't in #" + safe(room) + " on this machine, as its rooms were last listed"
			return nil
		}
		req.RoomPerson, req.ContactEpoch, req.RoomGen = true, shown.hostEpoch, shown.hostGen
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

// shownMembership is the membership of room the person sees from tab k
// (#664): the room tab's own, else the one the machine's rooms list. A
// listing that leaves rooms out names only the pairing for one it lacks;
// a broker that lists none names nothing, as before. ok is false when a
// whole listing lacks the room: a leave sent then could end a membership
// the person never saw.
func (m *Model) shownMembership(k viewKey, room string) (viewKey, bool) {
	if k.isHosted() && k.room == room {
		return k, !k.agentsOnly
	}
	if !m.knowsHosted(contactKey(k.contact)) {
		return viewKey{}, true
	}
	if tab := m.hostedTab(k.contact, room); tab != (viewKey{}) {
		return tab, true
	}
	if m.listedTab(k.contact, room).agentsOnly {
		return viewKey{}, false
	}
	list := m.hosted[k.contact]
	return viewKey{hostEpoch: list.Pairing}, list.Truncated
}

// hostedRooms are the rooms of the contact's that copies for you came
// from in the current pairing, sorted.
func (m *Model) hostedRooms(key viewKey) []string {
	if m.knowsHosted(key) {
		return m.listedHosted(key) // as the machine told it (#663)
	}
	t := m.contacts.threads[key.contact]
	if t == nil {
		return nil
	}
	epoch := m.contactEpoch(key)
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
func (m *Model) contactEpoch(key viewKey) int64 {
	for _, c := range m.contactsNow() {
		if c.IdentityKey == key.contact {
			return c.PairingEpoch
		}
	}
	return 0
}

// roomPostLine is /rooms post ROOM TEXT: the room, and the text exactly
// as typed.
type roomPostLine struct{ room, text string }

// roomPostCommand is /rooms post ROOM TEXT in a paired machine's tab:
// TEXT goes to that machine's room ROOM as you, in the pairing shown,
// for a room copies for you came from.
func (m *Model) roomPostCommand(p roomPostLine) tea.Cmd {
	key := m.conv.selected
	room, text := p.room, p.text
	switch {
	case !key.isContact():
		m.status = "open the tab of the machine whose room it is, then /rooms post ROOM TEXT"
		return nil
	case m.endedTab(key):
		m.status = endedTabRefusal
		return nil
	case key.agentsOnly:
		m.status = agentRoomNote
		return nil
	case !slices.Contains(m.hostedRooms(key), room):
		m.status = "no copies from #" + safe(room) + " came here for you from this machine; its host adds you first"
		return nil
	case m.contacts.send != nil:
		m.status = "the previous message to a workspace is still being sent"
		return nil
	}
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpRoomPost, ContactKey: key.contact,
		ContactEpoch: m.contactEpoch(key), RoomGen: m.hostedTab(key.contact, room).hostGen, MessageID: uuid.NewString(), Room: room, ContactText: text}
	if m.opts.Seal != nil {
		msg.Seal = m.opts.Seal(msg) // signed once, so a retry repeats it exactly (#662)
	}
	m.contacts.send = &contactOp{msg: msg, view: key}
	m.status = "posting to #" + safe(room) + " on that machine, as you…"
	return m.request(kindContactSend, msg, key.contact, msg.MessageID)
}

// afterWords is raw past its first n words and the spaces after them:
// the rest exactly as typed, inner spacing and line breaks kept.
func afterWords(raw string, n int) string {
	rest := raw
	for range n {
		rest = strings.TrimLeft(rest, " \t\n")
		if i := strings.IndexAny(rest, " \t\n"); i >= 0 {
			rest = rest[i:]
		} else {
			return ""
		}
	}
	return strings.TrimLeft(rest, " \t")
}

// roomNote is where a contact's room message belongs, shown after its
// head: the room there, and who wrote a relayed one.
func roomNote(v protocol.ContactMessageView) string {
	if v.Room == "" {
		return ""
	}
	note := " · #" + v.Room
	if a := v.Author; a != nil {
		note += " · by " + authorName(*a)
	}
	return mutedStyle.Render(safe(note))
}

// authorName is who wrote a relayed post: agent@workspace, or the
// workspace's person, the workspace by its own name, else the start of
// its key; never a bare "agent@".
func authorName(a messaging.RoomAuthor) string {
	where := a.Label
	if where == "" {
		where = protocol.ShortKey(a.Contact)
	}
	if a.Agent == "" {
		return where + " (person)"
	}
	return a.Agent + "@" + where
}

// peopleText is a room's paired machines' people (#643): "" for none.
// A name another machine also has is followed by the start of its key.
func (m *Model) peopleText(r protocol.RoomInfo) string {
	if len(r.People) == 0 {
		return ""
	}
	text := "  · people: " + strings.Join(m.peopleNames(r), ", ")
	if r.PeopleTruncated {
		text += fmt.Sprintf(" (+%d more)", r.PeopleTotal-len(r.People))
	}
	return text
}

// peopleNames are a room's people from paired machines, each as its name
// and machine, or the machine alone.
func (m *Model) peopleNames(r protocol.RoomInfo) []string {
	if len(r.People) == 0 {
		return nil
	}
	owners := labelOwners(append(peopleMachines(r.People), m.pairedMachines()...))
	names := make([]string, 0, len(r.People))
	for _, p := range r.People {
		label := personName(p, owners)
		if p.PersonName != "" {
			label = p.PersonName + " (" + label + ")"
		}
		names = append(names, safe(label))
	}
	return names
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
