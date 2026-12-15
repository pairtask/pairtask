package chat

import (
	"slices"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// hostedModel is remoteModel paired with home (epoch 3), whose room
// "studio" this side's person is in, and with a room "studio" of its own.
func hostedModel() *Model {
	m := remoteModel("home", "study")
	m.session.Capabilities = protocol.SessionCapabilities
	for i := range m.pairing.snapshot.Contacts {
		m.pairing.snapshot.Contacts[i].PairingEpoch = 3
		m.pairing.snapshot.Contacts[i].Confirmed = true
	}
	m.keepHosted([]protocol.HostedRoomList{{Contact: homeKey, Pairing: 3, Rooms: []protocol.HostedRoom{{Room: "studio", Gen: 1}}}})
	return m
}

// A room on a paired machine has its own tab, apart from the room of the
// same name here, labelled with its machine.
func TestARoomOnAnotherMachineHasItsOwnTab(t *testing.T) {
	m := hostedModel()
	m.refreshDirectory()
	k := hostedKey(homeKey, "studio")
	if !slices.Contains(m.conv.order, k) || !slices.Contains(m.conv.order, roomKey("studio")) {
		t.Fatalf("tabs %v", m.conv.order)
	}
	if k.isRoom() || !k.isHosted() || !k.isContact() || roomKey("studio").isHosted() {
		t.Fatal("a room tab on another machine is not a room here")
	}
	if got := m.conversationView(k).Label; got != "#studio · "+contactLabel(homeKey) {
		t.Fatalf("label %q", got)
	}
}

// Another pairing's list, or a machine that never listed its rooms,
// gives no tab.
func TestNoTabForAnotherPairing(t *testing.T) {
	m := hostedModel()
	m.pairing.snapshot.Contacts[0].PairingEpoch = 4
	if len(m.hostedViews()) != 0 {
		t.Fatalf("tabs for a past pairing: %v", m.hostedViews())
	}
}

// The tab shows that room's rows of the machine's thread, this pairing.
func TestTheRoomTabShowsItsRoomAlone(t *testing.T) {
	m := hostedModel()
	k := hostedKey(homeKey, "studio")
	th := m.contacts.thread(homeKey)
	for _, v := range []protocol.ContactMessageView{
		{ID: "a", Cursor: 1, Direction: "in", Room: "studio", PairingEpoch: 3},
		{ID: "b", Cursor: 2, Direction: "in", Room: "design", PairingEpoch: 3},
		{ID: "c", Cursor: 3, Direction: "in", PairingEpoch: 3},
		{ID: "d", Cursor: 4, Direction: "in", Room: "studio", PairingEpoch: 2},
	} {
		th.rows[rowKey(v)] = v
	}
	var ids []string
	for _, v := range m.tabRows(k, th) {
		ids = append(ids, v.ID)
	}
	if !slices.Equal(ids, []string{"a"}) {
		t.Fatalf("room tab rows %v", ids)
	}
	if got := len(m.tabRows(contactKey(homeKey), th)); got != 4 {
		t.Fatalf("machine tab rows %d", got)
	}
}

// Typing in the tab posts to that room on that machine, as you.
func TestTypingInTheRoomTabPostsToTheRoom(t *testing.T) {
	m := hostedModel()
	k := hostedKey(homeKey, "studio")
	m.conv.selected = k
	m.compose.editor.SetValue("hello room")
	m.hostedSubmit(k)
	op := m.contacts.send
	if op == nil {
		t.Fatalf("nothing sent: %s", m.status)
	}
	got := op.msg
	if got.ContactOp != protocol.ContactOpRoomPost || got.ContactKey != homeKey || got.Room != "studio" || got.ContactEpoch != 3 || got.ContactText != "hello room" {
		t.Fatalf("sent %+v", got)
	}
}

// A room you were taken out of refuses the post and keeps the draft.
func TestTheRoomTabRefusesWhenYouAreOut(t *testing.T) {
	m := hostedModel()
	k := hostedKey(homeKey, "studio")
	m.keepHosted([]protocol.HostedRoomList{{Contact: homeKey, Pairing: 3, Rooms: []protocol.HostedRoom{}}})
	m.compose.editor.SetValue("still here?")
	m.hostedSubmit(k)
	if m.contacts.send != nil || !strings.Contains(m.status, "aren't in #studio") {
		t.Fatalf("sent anyway: %+v %q", m.contacts.send, m.status)
	}
}

// /rooms lists the room under "On other machines" and opens it by
// NAME@MACHINE; a room you aren't in, or an unknown machine, is refused.
func TestRoomsOpensARoomOnAnotherMachine(t *testing.T) {
	m := hostedModel()
	rows := strings.Join(m.roomRows(), "\n")
	if !strings.Contains(rows, "On other machines") || !strings.Contains(rows, "/rooms open studio@home") {
		t.Fatalf("panel %q", rows)
	}
	if err := roomsArg("open studio@home"); err != nil {
		t.Fatal(err)
	}
	m.openNamed("studio@home")
	if m.conv.selected != hostedKey(homeKey, "studio") {
		t.Fatalf("selected %+v (%s)", m.conv.selected, m.status)
	}
	m.openNamed("design@home")
	if !strings.Contains(m.status, "aren't in #design") {
		t.Fatalf("status %q", m.status)
	}
	m.openNamed("studio@nowhere")
	if !strings.Contains(m.status, "no paired machine") {
		t.Fatalf("status %q", m.status)
	}
}
