package chat

import (
	"slices"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// /room is gone: /rooms is the one command for rooms, in the picker, in
// help, and when typed.
func TestRoomIsNoCommand(t *testing.T) {
	m := New(Options{})
	if names := m.commandCandidates("ro"); !slices.Equal(names, []string{"rooms"}) {
		t.Fatalf("picker offers %v for /ro", names)
	}
	if c := byName("room"); c.name != "" {
		t.Fatalf("/room still runs: %s", c.name)
	}
	for _, row := range m.helpRows() {
		if strings.Contains(row, "/room ") {
			t.Fatalf("help offers /room: %q", row)
		}
	}
}

// What the chat says about rooms names /rooms only.
func TestRoomWordingNamesRooms(t *testing.T) {
	m := New(Options{})
	m.panel = &panel{kind: panelRooms}
	if rows := strings.Join(m.roomRows(), "\n"); !strings.Contains(rows, "/rooms NAME creates one") || strings.Contains(rows, "/room ") {
		t.Fatalf("empty list: %q", rows)
	}
	if err := roomArg("add studio"); err == nil || strings.Contains(err.Error(), "/room ") {
		t.Fatalf("usage: %v", err)
	}
}

// /rooms open NAME takes exactly a name, and completes the rooms.
func TestRoomsOpenTakesOneName(t *testing.T) {
	for line, ok := range map[string]bool{"open studio": true, "open": false, "open studio extra": false, "open bad/name": false} {
		if err := roomsArg(argument(line)); (err == nil) != ok {
			t.Errorf("%q: %v", line, err)
		}
	}
	m := New(Options{})
	m.rooms = []protocol.RoomInfo{{ID: "groups"}, {ID: "studio"}}
	a, _ := splitArgLine("rooms open ")
	if got, want := m.argumentCandidates(a), []string{"groups", "studio"}; !slices.Equal(got, want) {
		t.Fatalf("offered %v, want %v", got, want)
	}
}

// In a paired machine's tab /rooms also offers post and leave, for its
// rooms; nowhere else, where they would do nothing.
func TestRoomsMenuOffersPostAndLeaveInAMachinesTab(t *testing.T) {
	m := remoteModel("home", "study")
	a, _ := splitArgLine("rooms ")
	if got := m.argumentCandidates(a); slices.Contains(got, actionPost) || slices.Contains(got, actionLeave) {
		t.Fatalf("offered outside a machine's tab: %v", got)
	}
	m.conv.selected = contactKey(homeKey)
	if got, want := m.argumentCandidates(a), []string{"studio", actionPost, actionLeave}; !slices.Equal(got, want) {
		t.Fatalf("offered %v, want %v", got, want)
	}
	if rows := strings.Join(m.roomRows(), "\n"); !strings.Contains(rows, "/rooms post ROOM TEXT · /rooms leave ROOM") {
		t.Fatalf("the list doesn't say how to post or leave: %q", rows)
	}
}
