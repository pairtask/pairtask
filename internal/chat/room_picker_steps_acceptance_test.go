package chat

import (
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestRoomsPickerStartsWithRoomsThenOffersTheirActions(t *testing.T) {
	m := New(Options{})
	m.rooms = []protocol.RoomInfo{{ID: "studio", Members: []string{"worker"},
		RemoteMembers: []protocol.RoomRemoteMember{{Agent: "worker", Workspace: "home", Contact: "home-key"}}}}
	choices := func(line string) []string {
		a, ok := splitArgLine(line)
		if !ok {
			t.Fatal(line)
		}
		return m.argumentCandidates(a)
	}
	local := choices("rooms studio ")
	if slices.Contains(local, "offer") {
		t.Errorf("offer outside team space: %v", local)
	}
	m.conv.selected = spaceKey("0123456789abcdef0123456789abcdef")
	for line, want := range map[string][]string{
		"rooms ":               {"studio", "groups"},
		"rooms studio ":        {"add", "add-person", "delete", "members", "offer", "remove", "remove-person"},
		"rooms studio remove ": {"@worker@here", "@worker@home"},
	} {
		got := choices(line)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%q got %v, want %v", line, got, want)
		}
	}
}
