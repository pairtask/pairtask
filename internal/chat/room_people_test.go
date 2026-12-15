package chat

import (
	"slices"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

var (
	studioKey = "sha256:" + strings.Repeat("c", 64)
	houseKey  = "sha256:" + strings.Repeat("e", 64)
)

// peopleModel has a room with one person in it and two paired machines.
func peopleModel(t *testing.T) *Model {
	t.Helper()
	m := New(Options{})
	m.rooms = []protocol.RoomInfo{{ID: "engineering", PeopleTotal: 1, People: []protocol.RoomPerson{{Contact: houseKey, Workspace: "home"}}}}
	m.pairing.snapshot = &protocol.PairingSnapshot{Contacts: []protocol.PairingContactView{
		{IdentityKey: studioKey, Name: "studio", Confirmed: true}, {IdentityKey: houseKey, Name: "home", Confirmed: true}}}
	return m
}

// add-person offers the machines whose person isn't in the room;
// remove-person the room's people, by the machine's name.
func TestPersonChoicesByMachine(t *testing.T) {
	m := peopleModel(t)
	for line, want := range map[string][]string{
		"rooms engineering add-person ":    {"studio"},
		"rooms engineering remove-person ": {"home"},
	} {
		a, ok := splitArgLine(line)
		if !ok {
			t.Fatal(line)
		}
		if got := m.argumentCandidates(a); !slices.Equal(got, want) {
			t.Errorf("%q got %v, want %v", line, got, want)
		}
	}
}

// Two machines with the same name are named by key, even when only one
// is offered, so the pick names the machine meant; the panel shows the
// start of the key beside the name.
func TestPersonChoicesKeepSameNamesApart(t *testing.T) {
	m := peopleModel(t)
	m.pairing.snapshot.Contacts[1].Name = "studio"
	m.rooms[0].People = []protocol.RoomPerson{{Contact: houseKey, Workspace: "studio"}}
	choices := m.personChoiceMap("engineering", actionAddPerson)
	if len(choices) != 1 || choices[studioKey] != studioKey {
		t.Fatalf("same-named machine not named by key: %v", choices)
	}
	if got := m.peopleText(m.rooms[0]); got != "  · people: studio ("+houseKey[:15]+"…)" {
		t.Fatalf("people %q", got)
	}
}

// A machine word resolves to its key; an unknown one resolves to nothing;
// a full key is taken as typed, and no label shaped like a key stands for
// another machine.
func TestPersonContact(t *testing.T) {
	m := peopleModel(t)
	choices := m.personChoiceMap("engineering", actionAddPerson)
	if personContact(choices, "studio") != studioKey || personContact(choices, "nowhere") != "" {
		t.Fatalf("choices %v", choices)
	}
	if got := personContact(map[string]string{houseKey: studioKey}, houseKey); got != houseKey {
		t.Fatalf("a key-shaped label shadowed the key: %s", got)
	}
}

// The room panel and count name a room's people apart from its agents.
func TestRoomPeopleShown(t *testing.T) {
	r := protocol.RoomInfo{ID: "engineering", Members: []string{"worker"}, PeopleTotal: 2,
		People: []protocol.RoomPerson{{Contact: houseKey, Workspace: "home"}, {Contact: studioKey}}}
	if got := memberCount(r); got != "1 members, 2 people" {
		t.Fatalf("count %q", got)
	}
	if got := peopleModel(t).peopleText(r); got != "  · people: home, "+studioKey[:15] {
		t.Fatalf("people %q", got)
	}
}

// /rooms leave outside a paired machine's tab sends nothing and says
// where to run it.
func TestLeaveNeedsTheMachinesTab(t *testing.T) {
	m := peopleModel(t)
	if cmd := m.leaveHostedCommand([]string{actionLeave, "engineering"}); cmd != nil || !strings.Contains(m.status, "open the tab") {
		t.Fatalf("status %q", m.status)
	}
}
