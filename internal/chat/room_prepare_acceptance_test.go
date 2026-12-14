package chat

import "testing"

type noRoomWrites struct{ Transport }

// A stale choice at the end must not leak pending requests or queue a
// partial edit for later delivery.
func TestRoomsRejectWholeEditOnStaleLastChoice(t *testing.T) {
	m := remoteModel("home", "study")
	m.transport = noRoomWrites{}
	word := "@worker@home"
	m.rememberPick(word, homeKey)
	m.pairing.snapshot.Contacts[0].LocalName = "elsewhere"
	cmd := m.roomMembersCommand([]string{"add", "studio", "@local", word})
	if cmd != nil {
		t.Fatal("stale choice accepted")
	}
	if len(m.pending) != 0 {
		t.Errorf("rejected changes left %d pending", len(m.pending))
	}
	if len(m.outbox) != 0 {
		t.Errorf("rejected changes queued %d writes", len(m.outbox))
	}
}
