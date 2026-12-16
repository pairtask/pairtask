package chat

import (
	"github.com/pairtask/pairtask/internal/protocol"
	"testing"
)

func TestReviewHostedEndedLeave(t *testing.T) {
	m := hostedModel()
	m.openNamed("studio@home")
	m.compose.editor.SetValue("old")
	m.keepHosted([]protocol.HostedRoomList{{Contact: homeKey, Pairing: 3, Rooms: []protocol.HostedRoom{{Room: "studio", Gen: 2}}}})
	if m.leaveHostedCommand([]string{"leave", "studio"}) != nil {
		t.Fatal("ended tab initiated a leave against the current membership")
	}
}
