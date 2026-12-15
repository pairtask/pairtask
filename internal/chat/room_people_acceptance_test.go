package chat_test

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// roomCopyHarness opens a paired machine's tab whose page holds a copy of
// its room "engineering" for this side's person (#643).
func roomCopyHarness(t *testing.T) (*chatHarness, string) {
	t.Helper()
	contact := "sha256:" + strings.Repeat("a", 64)
	h := contactChatHarness(t, contactChatRow(contact, "Peer", true))
	h.input(chatKey(tea.KeyTab, 0))
	req := h.take(protocol.TypeOperatorContact)
	copy := protocol.ContactMessageView{ID: "host-post", Contact: contact, Direction: "in", Seq: 1, CreatedAt: time.Now(), Text: "hello room",
		Cursor: 1, Room: "engineering", Person: &messaging.RoomPerson{To: true, Gen: 1}}
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorContactResult,
		ContactPage: &protocol.ContactMessagePage{Contact: contact, OwnIdentity: "sha256:" + strings.Repeat("b", 64), Messages: []protocol.ContactMessageView{copy}}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	return h, contact
}

// The copy shows which room of the machine's it came from.
func TestRoomCopyShowsItsRoom(t *testing.T) {
	h, _ := roomCopyHarness(t)
	if !strings.Contains(screenOf(h), "#engineering") {
		t.Fatalf("copy doesn't name its room:\n%s", screenOf(h))
	}
}

// /rooms post ROOM TEXT in the machine's tab posts to that room of the
// machine's as you, in the pairing shown; a draft that merely starts with
// "#" goes as written.
func TestRoomPostFromTheMachinesTab(t *testing.T) {
	h, contact := roomCopyHarness(t)
	v2Command(h, "/rooms post engineering hi there")
	req := h.take(protocol.TypeOperatorContact)
	if req.ContactOp != protocol.ContactOpRoomPost || req.ContactKey != contact || req.Room != "engineering" || req.ContactText != "hi there" {
		t.Fatalf("room post: %+v", req)
	}
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactOp: protocol.ContactOpRoomPost, ContactKey: contact,
		ContactMessage: &protocol.ContactMessageView{ID: req.MessageID, Contact: contact, Direction: "out", Text: "hi there", Room: "engineering", Cursor: 2}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v2Type(h, "#engineering hi again")
	h.input(chatKey(tea.KeyEnter, 0))
	plain := h.take(protocol.TypeOperatorContact)
	if plain.ContactOp != protocol.ContactOpSend || plain.Room != "" || plain.ContactText != "#engineering hi again" {
		t.Fatalf("a plain draft became a room post: %+v", plain)
	}
}

// A room only agents got copies of is no room you can post to.
func TestRoomPostNeedsACopyForYou(t *testing.T) {
	h, _ := roomCopyHarness(t)
	v2Command(h, "/rooms post design hello")
	if h.m.State().InFlight != 0 || !strings.Contains(h.m.State().Status, "no copies from #design") {
		t.Fatalf("status %q", h.m.State().Status)
	}
}

// /rooms leave ROOM in the machine's tab leaves its room as you; with an
// agent, that agent leaves instead.
func TestLeaveTheMachinesRoom(t *testing.T) {
	h, contact := roomCopyHarness(t)
	v2Command(h, "/rooms leave engineering")
	req := h.take(protocol.TypeOperatorRoom)
	if req.RoomOp != protocol.RoomOpLeaveHosted || !req.RoomPerson || req.ContactKey != contact || req.Room != "engineering" || req.AgentID != "" {
		t.Fatalf("person leave: %+v", req)
	}
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorRoomResult, RoomList: &protocol.RoomList{}})
	v2Command(h, "/rooms leave engineering @worker")
	agent := h.take(protocol.TypeOperatorRoom)
	if agent.RoomOp != protocol.RoomOpLeaveHosted || agent.RoomPerson || agent.AgentID != "worker" || agent.ContactKey != contact {
		t.Fatalf("agent leave: %+v", agent)
	}
}
