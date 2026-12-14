package chat

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Menu entries are acted upon by text. Two identical entries cannot
// distinguish a room from an action.
func TestRoomsPickerDoesNotOfferTwoIdenticalChoices(t *testing.T) {
	m := New(Options{})
	m.conv.selected = spaceKey("0123456789abcdef0123456789abcdef")
	m.rooms = []protocol.RoomInfo{{ID: "groups"}, {ID: "offer"}}
	seen := map[string]bool{}
	for _, name := range m.argumentCandidates(argLine{name: "rooms"}) {
		if seen[name] {
			t.Errorf("ambiguous duplicate %q in /rooms", name)
		}
		seen[name] = true
	}
}
