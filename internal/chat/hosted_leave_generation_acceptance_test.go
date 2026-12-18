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
			if got.RoomOp != protocol.RoomOpLeaveHosted || !got.RoomPerson || got.ContactKey != homeKey || got.Room != "studio" {
				t.Fatalf("wrong leave: op=%q contact=%q room=%q person=%t", got.RoomOp, got.ContactKey, got.Room, got.RoomPerson)
			}
			if got.ContactEpoch != 3 || got.RoomGen != 9 {
				t.Fatalf("leave names %d/%d, want the listed membership 3/9", got.ContactEpoch, got.RoomGen)
			}
		})
	}
}
