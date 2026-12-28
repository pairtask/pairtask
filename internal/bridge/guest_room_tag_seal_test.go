package bridge

import (
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

// A guest's tag for the person here is part of what its seal signs: shown
// as signed it verifies, added or dropped on the way it doesn't.
func TestGuestRoomTagIsPartOfTheSeal(t *testing.T) {
	tagged := roomLinkHere()
	tagged.Person = &messaging.RoomPerson{Tagged: true}
	shown := []string{protocol.OperatorID}
	for name, c := range map[string]struct {
		link     protocol.PeerLink
		mentions []string
		want     signing.State
	}{
		"signed and shown": {tagged, shown, signing.Verified},
		"dropped":          {tagged, nil, signing.Invalid},
		"added":            {roomLinkHere(), shown, signing.Invalid},
		"no tag":           {roomLinkHere(), nil, signing.Verified},
	} {
		t.Run(name, func(t *testing.T) {
			f := guestPostFixture(t, c.link)
			f.message.Mentions = c.mentions
			requireBridgeState(t, f.deliver(t), c.want)
		})
	}
}
