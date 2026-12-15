package chat

import (
	"github.com/pairtask/pairtask/internal/protocol"
	"testing"
)

func TestReviewHostedDraftMembership(t *testing.T) {
	for _, tc := range []struct {
		name  string
		epoch int64
		gen   uint64
	}{
		{"reinvited", 3, 2}, {"paired again", 4, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := hostedModel()
			m.openNamed("studio@home")
			m.compose.editor.SetValue("draft from old membership")
			m.keepHosted([]protocol.HostedRoomList{{Contact: homeKey, Pairing: 3}})
			m.refreshDirectory()
			m.pairing.snapshot.Contacts[0].PairingEpoch = tc.epoch
			m.keepHosted([]protocol.HostedRoomList{{Contact: homeKey, Pairing: tc.epoch, Rooms: []protocol.HostedRoom{{Room: "studio", Gen: tc.gen}}}})
			m.openNamed("studio@home")
			m.enter()
			if op := m.contacts.send; op != nil {
				t.Fatalf("old draft sent to %s at epoch %d", op.msg.Room, op.msg.ContactEpoch)
			}
		})
	}
}

func TestReviewHostedSendResultPreservesOtherDraft(t *testing.T) {
	m := hostedModel()
	m.openNamed("studio@home")
	m.compose.editor.SetValue("same text")
	m.enter()
	op := m.contacts.send
	if op == nil {
		t.Fatal(m.status)
	}
	if !m.selectView(contactKey(homeKey)) {
		t.Fatal(m.status)
	}
	m.compose.editor.SetValue("same text")
	m.contactSendResult(pendingRequest{ids: []string{homeKey, op.msg.MessageID}}, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactMessage: &protocol.ContactMessageView{ID: op.msg.MessageID, Room: "studio", PairingEpoch: 3, Direction: "out"}})
	if m.compose.draftEmpty() {
		t.Fatal("hosted send cleared private draft")
	}
}

func TestReviewHostedAck(t *testing.T) {
	for _, arg := range []argument{"all", "#7"} {
		t.Run(string(arg), func(t *testing.T) {
			m := hostedModel()
			m.openNamed("studio@home")
			m.pairing.snapshot.AcksAvailable = true
			th := m.contacts.thread(homeKey)
			th.acks = &protocol.ContactAckSummary{Unacked: 1, AckUpto: 7}
			row := protocol.ContactMessageView{ID: "private", Cursor: 7, Direction: "in", PairingEpoch: 3, AckState: protocol.AckNeeded}
			th.rows[rowKey(row)] = row
			m.ackCommand(arg)
			for _, op := range m.contacts.acking {
				t.Fatalf("room acknowledged unseen private row: ids=%v upto=%d", op.msg.ContactAck, op.msg.ContactAckUpto)
			}
		})
	}
}

func TestReviewHostedCommandGuard(t *testing.T) {
	m := hostedModel()
	m.openNamed("studio@home")
	m.compose.editor.SetValue("/rooms open studio@home")
	m.enter()
	if m.contacts.send != nil {
		t.Fatal("command-like pasted text posted to room on first Enter")
	}
}
