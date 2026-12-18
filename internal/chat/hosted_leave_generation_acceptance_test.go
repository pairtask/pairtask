package chat

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

type hostedLeaveCapture struct {
	Transport
	sent protocol.Message
}

func (c *hostedLeaveCapture) Request(m protocol.Message) (string, error) {
	c.sent = m
	return m.RequestID, nil
}

func TestHostedLeaveNamesDisplayedMembership(t *testing.T) {
	for _, tab := range []string{"machine", "room"} {
		t.Run(tab, func(t *testing.T) {
			m := hostedModel()
			capture := &hostedLeaveCapture{}
			m.transport = capture
			m.keepHosted([]protocol.HostedRoomList{{Contact: homeKey, Pairing: 3, Rooms: []protocol.HostedRoom{{Room: "studio", Gen: 9}}}})
			m.conv.selected = contactKey(homeKey)
			if tab == "room" {
				m.conv.selected = m.hostedTab(homeKey, "studio")
			}
			cmd := m.leaveHostedCommand([]string{"leave", "studio"})
			if cmd == nil {
				t.Fatalf("no leave request: %s", m.status)
			}
			cmd()
			got := capture.sent
			leaveEqual(t, "operation", got.RoomOp, protocol.RoomOpLeaveHosted)
			leaveEqual(t, "person", got.RoomPerson, true)
			leaveEqual(t, "contact", got.ContactKey, homeKey)
			leaveEqual(t, "room", got.Room, "studio")
			leaveEqual(t, "pairing", got.ContactEpoch, 3)
			leaveEqual(t, "generation", got.RoomGen, 9)
		})
	}
}

func leaveEqual[T comparable](t *testing.T, field string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, want %v", field, got, want)
	}
}
