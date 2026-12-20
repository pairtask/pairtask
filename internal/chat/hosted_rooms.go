package chat

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Rooms on another machine (#663). A paired machine that hosts a room
// tells this side when its person is in it, before any post; the room
// then has a tab here, "#room · machine", that shows that room's posts and
// posts what is typed in it to that room, as this side's person. It is
// never a room here: a room of the same name here is another tab, and
// /rooms NAME never opens or makes this one.

// hostedKey is the tab of room on the paired machine contact, in no
// particular membership: what a command names before it is looked up.
func hostedKey(contact, room string) viewKey { return viewKey{contact: contact, room: room} }

// hostedTab is the tab of room on contact in the membership open now;
// the zero key when this side's person isn't in it.
func (m *Model) hostedTab(contact, room string) viewKey {
	list := m.hosted[contact]
	if !m.knowsHosted(contactKey(contact)) {
		return viewKey{}
	}
	for _, r := range list.Rooms {
		if r.Room == room {
			return viewKey{contact: contact, room: room, hostEpoch: list.Pairing, hostGen: r.Gen}
		}
	}
	return viewKey{}
}

// endedTab: a room tab of a membership that ended; it acts on nothing.
func (m *Model) endedTab(k viewKey) bool { return k.isHosted() && !m.current(k) }

// endedTabRefusal is what an ended room tab says to anything that acts.
const endedTabRefusal = "this tab is from an earlier membership of its room; nothing here acts on the room now"

// current: the tab's membership is the one open now.
func (m *Model) current(k viewKey) bool {
	return k.isHosted() && m.listedTab(k.contact, k.room) == k
}

// isHosted: the tab of a room on a paired machine.
func (k viewKey) isHosted() bool { return k.contact != "" && k.room != "" }

// keepHosted takes the snapshot's rooms on paired machines: a machine
// the snapshot lists is known, one it doesn't is unknown.
func (m *Model) keepHosted(lists []protocol.HostedRoomList) {
	m.hosted = map[string]protocol.HostedRoomList{}
	for _, l := range lists {
		m.hosted[l.Contact] = l
	}
}

// listedHosted are the rooms of contact this side's person is in, as the
// broker last said, in the pairing shown; none for another pairing.
func (m *Model) listedHosted(k viewKey) []string {
	if !m.knowsHosted(k) {
		return nil
	}
	list := m.hosted[k.contact]
	rooms := make([]string, 0, len(list.Rooms))
	for _, r := range list.Rooms {
		rooms = append(rooms, r.Room)
	}
	return rooms
}

// knowsHosted: the broker listed contact's rooms for the pairing shown.
// An older machine never tells its rooms; then they are read from the
// copies that came.
func (m *Model) knowsHosted(k viewKey) bool {
	c, paired := m.contact(k.contact)
	if !paired || !c.Confirmed {
		return false
	}
	if unpairedHere(c) || c.State == "unpaired" {
		return false
	}
	list, ok := m.hosted[k.contact]
	return ok && list.Pairing == c.PairingEpoch
}

// hostedViews are the tabs of rooms on paired machines, each in the
// membership open now.
func (m *Model) hostedViews() []viewKey {
	var keys []viewKey
	for _, c := range m.contactsNow() {
		keys = append(keys, m.listedTabs(c)...)
	}
	return keys
}

// hostedLabel names a room on a paired machine: "#room · machine".
func hostedLabel(k viewKey) string {
	return "#" + safe(k.room) + " · " + contactLabel(k.contact)
}

// hostedTabLabel is hostedLabel, marked when the tab's membership ended.
func (m *Model) hostedTabLabel(k viewKey) string {
	if m.current(k) {
		return hostedLabel(k)
	}
	return hostedLabel(k) + " (ended)"
}

// inHostedRoom: a row of a paired machine's thread belongs to the tab of
// its room there, in the tab's pairing.
func (m *Model) inHostedRoom(k viewKey, v protocol.ContactMessageView) bool {
	return !k.agentsOnly && v.Room == k.room && v.PairingEpoch == k.hostEpoch
}

// hostedPostProblem is why a room tab can't post now, "" when it can.
func (m *Model) hostedPostProblem(k viewKey) string {
	switch {
	case !m.current(k):
		return "this tab is from an earlier membership of #" + safe(k.room) + "; its draft stays here and isn't sent"
	case k.agentsOnly:
		return agentRoomNote
	case !m.ready():
		return "not connected; the draft is kept"
	case m.contacts.send != nil:
		return "the previous message to a workspace is still being sent"
	}
	return m.sendRefusal(k.contact)
}

// hostedSubmit posts the draft to the open room tab's room on its
// machine, as this side's person. A refusal keeps the draft.
func (m *Model) hostedSubmit(k viewKey) tea.Cmd {
	if m.compose.draftEmpty() {
		return m.emptySubmit(k)
	}
	if problem := m.hostedPostProblem(k); problem != "" {
		m.status = problem
		return nil
	}
	if m.compose.private.on { // never a private draft into a room (#663)
		m.status = "a private draft goes to their operator alone: send it from the machine's ⇄ tab"
		return nil
	}
	if m.guardSend() || m.contactSendHeld(k.contact) {
		return nil // pasted command text, or the machine's sends are held
	}
	draft := m.compose.editor.Value()
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpRoomPost, ContactKey: k.contact,
		ContactEpoch: k.hostEpoch, RoomGen: k.hostGen, MessageID: uuid.NewString(), Room: k.room, ContactText: draft}
	if m.opts.Seal != nil {
		msg.Seal = m.opts.Seal(msg) // signed once, so a retry repeats it exactly (#662)
	}
	m.contacts.send = &contactOp{msg: msg, draft: draft, view: k}
	m.status = "posting to " + hostedLabel(k) + " as you…"
	return m.request(kindContactSend, msg, k.contact, msg.MessageID)
}

// tabRows are the rows a tab draws, oldest first: the machine's whole
// thread, or a room tab's room alone.
func (m *Model) tabRows(k viewKey, t *contactThread) []protocol.ContactMessageView {
	rows := t.ordered()
	if !k.isHosted() {
		return rows
	}
	return slices.DeleteFunc(rows, func(v protocol.ContactMessageView) bool { return !m.inHostedRoom(k, v) })
}

// hostedUnread is how many of a room tab's posts are unread; each is
// counted once, read in either tab.
func (m *Model) hostedUnread(k viewKey) int {
	t := m.contacts.threads[k.contact]
	if t == nil {
		return 0
	}
	n := 0
	for _, v := range t.rows {
		if m.unreadInRoom(k, v) {
			n++
		}
	}
	return n
}

// unreadInRoom: v is an unread post of the room tab's room.
func (m *Model) unreadInRoom(k viewKey, v protocol.ContactMessageView) bool {
	if v.Direction != "in" || !unreadHere(v) {
		return false
	}
	return m.inHostedRoom(k, v)
}

// hostedRows are the /rooms panel's rooms on paired machines, each with
// how to open it.
func (m *Model) hostedRows() []string {
	keys := m.hostedViews()
	cuts := m.hostedCuts()
	if len(keys) == 0 && len(cuts) == 0 {
		return nil
	}
	rows := []string{"", titleStyle.Render("On other machines")}
	for _, k := range keys {
		host, _ := m.roomHost(k)
		rows = append(rows, "  #"+safe(k.room)+" · "+host+"  "+m.hostedMembers(k)+mutedStyle.Render("  /rooms open "+safe(k.room)+"@"+safe(m.openWord(k))))
	}
	return append(rows, cuts...)
}

// openWord names a machine in /rooms open: what the chat calls it, or its
// key where that is no one word.
func (m *Model) openWord(k viewKey) string {
	c, _ := m.contact(k.contact)
	if m.machineNamed(pickLabel(c)) != k.contact {
		return k.contact // shared with another machine, or no one word
	}
	return remoteAgent{label: pickLabel(c), contact: k.contact}.where(nil)
}

// openNamed is /rooms open NAME: a room here by that exact name, or with
// @MACHINE a room on that machine for you or your agents.
func (m *Model) openNamed(name string) tea.Cmd {
	room, machine, remote := strings.Cut(name, "@")
	if !remote {
		return m.openRoom(name)
	}
	contact := m.machineNamed(machine)
	k := m.listedTab(contact, room)
	if k.contact == "" {
		k = hostedKey(contact, room) // for the refusal: no such machine, or not in it
	}
	if problem := m.openProblem(k, machine); problem != "" {
		m.status = problem
		return nil
	}
	m.refreshDirectory()
	m.selectView(k)
	return nil
}

// openProblem is why the room tab k, asked for by the machine word typed,
// can't open; "" when it can.
func (m *Model) openProblem(k viewKey, typed string) string {
	switch {
	case k.contact == "":
		return "no paired machine is called " + safe(typed) + "; /pair status lists them"
	case !m.current(k):
		return "you aren't in #" + safe(k.room) + " on " + contactLabel(k.contact) + "; its host adds you"
	}
	return ""
}

// machineNamed is the paired machine a word names: by its whole key, or
// by the one name the chat gives it; "" for none or more than one.
func (m *Model) machineNamed(word string) string {
	var found []string
	for _, c := range m.contactsNow() {
		if c.IdentityKey == word {
			return word
		}
		if callsMachine(c, word) {
			found = append(found, c.IdentityKey)
		}
	}
	if len(found) != 1 {
		return ""
	}
	return found[0]
}

// callsMachine: word is the machine's label here, or, for a machine with
// no name, the short id it is shown by (#673).
func callsMachine(c protocol.PairingContactView, word string) bool {
	if pickLabel(c) == word {
		return true
	}
	return unnamed(c) && machineName(c) == word
}
