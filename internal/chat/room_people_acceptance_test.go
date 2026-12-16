package chat_test

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// roomCopyHarness opens a paired machine's tab, at pairing contactEpoch,
// whose page holds copies for this side's person (#643): of its room
// "engineering" in that pairing, and of "design" in pairing copyEpoch.
func roomCopyHarness(t *testing.T, contactEpoch, copyEpoch int64) (*chatHarness, string) {
	t.Helper()
	contact := "sha256:" + strings.Repeat("a", 64)
	row := contactChatRow(contact, "Peer", true)
	row.PairingEpoch = contactEpoch
	h := contactChatHarness(t, row)
	h.input(chatKey(tea.KeyTab, 0))
	req := h.take(protocol.TypeOperatorContact)
	copy := func(id, room string, epoch int64, n int64) protocol.ContactMessageView {
		return protocol.ContactMessageView{ID: id, Contact: contact, Direction: "in", Seq: uint64(n), CreatedAt: time.Now(), Text: "hello room",
			Cursor: n, Room: room, PairingEpoch: epoch, Person: &messaging.RoomPerson{To: true, Gen: 1}}
	}
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorContactResult,
		ContactPage: &protocol.ContactMessagePage{Contact: contact, OwnIdentity: "sha256:" + strings.Repeat("b", 64),
			Messages: []protocol.ContactMessageView{copy("host-post", "engineering", contactEpoch, 1), copy("old-post", "design", copyEpoch, 2)}}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	return h, contact
}

// The copy shows which room of the machine's it came from.
func TestRoomCopyShowsItsRoom(t *testing.T) {
	h, _ := roomCopyHarness(t, 7, 7)
	if !strings.Contains(screenOf(h), "#engineering") {
		t.Fatalf("copy doesn't name its room:\n%s", screenOf(h))
	}
}

// /rooms post ROOM TEXT in the machine's tab posts to that room of the
// machine's as you, in the pairing shown; a draft that merely starts with
// "#" goes as written, to the machine, pinned to the pairing it was written
// under.
func TestRoomPostFromTheMachinesTab(t *testing.T) {
	h, contact := roomCopyHarness(t, 7, 6)
	v2Command(h, "/rooms post engineering hi  there")
	req := h.take(protocol.TypeOperatorContact)
	want := roomPost{protocol.ContactOpRoomPost, contact, "engineering", "hi  there", 7}
	if got := postOf(req); got != want {
		t.Fatalf("room post: %+v", req)
	}
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactOp: protocol.ContactOpRoomPost, ContactKey: contact,
		ContactMessage: &protocol.ContactMessageView{ID: req.MessageID, Contact: contact, Direction: "out", Text: "hi there", Room: "engineering", Cursor: 2}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v2Type(h, "#engineering hi again")
	h.input(chatKey(tea.KeyEnter, 0))
	plain := h.take(protocol.TypeOperatorContact)
	if got := postOf(plain); got != (roomPost{protocol.ContactOpSend, contact, "", "#engineering hi again", 7}) { // pinned to its pairing (#663)
		t.Fatalf("a plain draft became a room post: %+v", plain)
	}
}

// A room whose copies for you came in an earlier pairing, or none, is no
// room you can post to; nor is any while the pairing isn't known.
func TestRoomPostNeedsACopyForYouInThisPairing(t *testing.T) {
	h, _ := roomCopyHarness(t, 7, 6)
	for _, room := range []string{"design", "lobby"} {
		v2Command(h, "/rooms post "+room+" hello")
		if h.m.State().InFlight != 0 || !strings.Contains(h.m.State().Status, "no copies from #"+room) {
			t.Fatalf("%s: status %q", room, h.m.State().Status)
		}
	}
	unknown, _ := roomCopyHarness(t, 0, 0)
	v2Command(unknown, "/rooms post engineering hello")
	if unknown.m.State().InFlight != 0 {
		t.Fatalf("posted without a known pairing: %q", unknown.m.State().Status)
	}
}

// /rooms leave ROOM in the machine's tab leaves its room as you; with an
// agent, that agent leaves instead.
func TestLeaveTheMachinesRoom(t *testing.T) {
	h, contact := roomCopyHarness(t, 7, 7)
	v2Command(h, "/rooms leave engineering")
	req := h.take(protocol.TypeOperatorRoom)
	leave := roomLeave{op: protocol.RoomOpLeaveHosted, room: "engineering", contact: contact}
	if got, want := leaveOf(req), withPerson(leave); got != want {
		t.Fatalf("person leave: %+v", req)
	}
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorRoomResult, RoomList: &protocol.RoomList{}})
	v2Command(h, "/rooms leave engineering @worker")
	agent := h.take(protocol.TypeOperatorRoom)
	leave.agent = "worker"
	if got := leaveOf(agent); got != leave {
		t.Fatalf("agent leave: %+v", agent)
	}
}

// roomPost is what a contact request says of a post: op, machine, room,
// text and pairing.
type roomPost struct {
	op, contact, room, text string
	epoch                   int64
}

func postOf(m protocol.Message) roomPost {
	return roomPost{m.ContactOp, m.ContactKey, m.Room, m.ContactText, m.ContactEpoch}
}

// roomLeave is what a room request says of a leave: op, room, machine,
// agent and whether it is the person's.
type roomLeave struct {
	op, room, contact, agent string
	person                   bool
}

func leaveOf(m protocol.Message) roomLeave {
	return roomLeave{m.RoomOp, m.Room, m.ContactKey, m.AgentID, m.RoomPerson}
}

func withPerson(l roomLeave) roomLeave {
	l.person = true
	return l
}
