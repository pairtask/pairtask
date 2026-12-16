package chat

import (
	"github.com/pairtask/pairtask/internal/protocol"
	"testing"
)

func TestReviewHostedRenderAfterRepair(t *testing.T) {
	m := hostedModel()
	old := m.hostedTab(homeKey, "studio")
	m.pairing.snapshot.Contacts[0].PairingEpoch = 4
	m.keepHosted([]protocol.HostedRoomList{{Contact: homeKey, Pairing: 4, Rooms: []protocol.HostedRoom{{Room: "studio", Gen: 1}}}})
	current := m.hostedTab(homeKey, "studio")
	th := m.contacts.thread(homeKey)
	for _, v := range []protocol.ContactMessageView{
		{ID: "old", Cursor: 1, Direction: "in", Room: "studio", PairingEpoch: 3},
		{ID: "new", Cursor: 2, Direction: "in", Room: "studio", PairingEpoch: 4},
	} {
		th.rows[rowKey(v)] = v
	}
	first := m.tabLines(old).spans
	if len(first) != 1 || first[0].id != "old" {
		t.Fatalf("old tab setup: %+v", first)
	}
	second := m.tabLines(current).spans
	if len(second) != 1 || second[0].id != "new" {
		t.Fatalf("new tab shows wrong pairing: %+v", second)
	}
}

func TestReviewHostedEndedCommand(t *testing.T) {
	m := hostedModel()
	m.openNamed("studio@home")
	m.compose.editor.SetValue("old")
	m.keepHosted([]protocol.HostedRoomList{{Contact: homeKey, Pairing: 3, Rooms: []protocol.HostedRoom{{Room: "studio", Gen: 2}}}})
	m.roomPostCommand(roomPostLine{room: "studio", text: "old"})
	if op := m.contacts.send; op != nil {
		t.Fatalf("ended tab command sent with gen %d", op.msg.RoomGen)
	}
}
