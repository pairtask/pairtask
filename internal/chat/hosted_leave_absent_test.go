package chat

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A re-add between the snapshot and the request would turn a wildcard
// into a leave of a membership the person never saw.
func TestHostedLeaveAbsentFromCurrentList(t *testing.T) {
	m := hostedModel()
	m.transport = &hostedLeaveCapture{}
	m.keepHosted([]protocol.HostedRoomList{{Contact: homeKey, Pairing: 3}})
	m.conv.selected = contactKey(homeKey)
	if cmd := m.leaveHostedCommand([]string{"leave", "studio"}); cmd != nil {
		t.Fatal("sent a leave for an unlisted membership")
	}
}
