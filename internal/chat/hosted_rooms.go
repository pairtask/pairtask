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

// hostedKey is the tab of room on the paired machine contact.
func hostedKey(contact, room string) viewKey { return viewKey{contact: contact, room: room} }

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
func (m *Model) listedHosted(contact string) []string {
	list, ok := m.hosted[contact]
	if !ok || list.Pairing != m.contactEpoch(contactKey(contact)) {
		return nil
	}
	rooms := make([]string, 0, len(list.Rooms))
	for _, r := range list.Rooms {
		rooms = append(rooms, r.Room)
	}
	return rooms
}

// knowsHosted: the broker listed contact's rooms for the pairing shown.
// An older machine never tells its rooms; then they are read from the
// copies that came.
func (m *Model) knowsHosted(contact string) bool {
	list, ok := m.hosted[contact]
	return ok && list.Pairing == m.contactEpoch(contactKey(contact))
}

// hostedViews are the tabs of rooms on paired machines.
func (m *Model) hostedViews() []viewKey {
	var keys []viewKey
	for _, c := range m.contactsNow() {
		for _, room := range m.listedHosted(c.IdentityKey) {
			keys = append(keys, hostedKey(c.IdentityKey, room))
		}
	}
	return keys
}

// hostedLabel names a room on a paired machine: "#room · machine".
func hostedLabel(k viewKey) string {
	return "#" + safe(k.room) + " · " + contactLabel(k.contact)
}

// inHostedRoom: a row of a paired machine's thread belongs to the tab of
// its room there, in the pairing shown.
func (m *Model) inHostedRoom(k viewKey, v protocol.ContactMessageView) bool {
	return v.Room == k.room && v.PairingEpoch == m.contactEpoch(k)
}

// hostedSubmit posts the draft to the open room tab's room on its
// machine, as this side's person. A refusal keeps the draft.
func (m *Model) hostedSubmit(k viewKey) tea.Cmd {
	if !slices.Contains(m.hostedRooms(k), k.room) {
		m.status = "you aren't in #" + safe(k.room) + " on that machine any more"
		return nil
	}
	draft := m.compose.editor.Value()
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpRoomPost, ContactKey: k.contact,
		ContactEpoch: m.contactEpoch(k), MessageID: uuid.NewString(), Room: k.room, ContactText: draft}
	m.contacts.send = &contactOp{msg: msg, draft: draft}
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
		if v.Direction == "in" && unreadHere(v) && m.inHostedRoom(k, v) {
			n++
		}
	}
	return n
}

// hostedRows are the /rooms panel's rooms on paired machines, each with
// how to open it.
func (m *Model) hostedRows() []string {
	keys := m.hostedViews()
	if len(keys) == 0 {
		return nil
	}
	rows := []string{"", titleStyle.Render("On other machines")}
	for _, k := range keys {
		rows = append(rows, "  "+hostedLabel(k)+mutedStyle.Render("  /rooms open "+safe(k.room)+"@"+safe(m.openWord(k.contact))))
	}
	return rows
}

// openWord names a machine in /rooms open: what the chat calls it, or its
// key where that is no one word.
func (m *Model) openWord(contact string) string {
	c, _ := m.contact(contact)
	if m.machineNamed(pickLabel(c)) != contact {
		return contact // shared with another machine, or no one word
	}
	return remoteAgent{label: pickLabel(c), contact: contact}.where(nil)
}

// openNamed is /rooms open NAME: a room here by that exact name, or with
// @MACHINE that machine's room, which must be one you are in.
func (m *Model) openNamed(name string) tea.Cmd {
	room, machine, remote := strings.Cut(name, "@")
	if !remote {
		return m.openRoom(name)
	}
	contact := m.machineNamed(machine)
	if contact == "" {
		m.status = "no paired machine is called " + safe(machine) + "; /pair status lists them"
		return nil
	}
	if !slices.Contains(m.listedHosted(contact), room) {
		m.status = "you aren't in #" + safe(room) + " on " + contactLabel(contact) + "; its host adds you"
		return nil
	}
	m.refreshDirectory()
	m.selectView(hostedKey(contact, room))
	return nil
}

// machineNamed is the paired machine a word names: by its whole key, or
// by the one name the chat gives it; "" for none or more than one.
func (m *Model) machineNamed(word string) string {
	var found []string
	for _, c := range m.contactsNow() {
		if c.IdentityKey == word {
			return word
		}
		if pickLabel(c) == word {
			found = append(found, c.IdentityKey)
		}
	}
	if len(found) != 1 {
		return ""
	}
	return found[0]
}
