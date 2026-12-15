package chat

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestRoomPersonNamesKeepMachines(t *testing.T) {
	m := peopleModel(t)
	m.rooms[0].People = []protocol.RoomPerson{{Contact: houseKey, Workspace: "home", PersonName: "Sam"}, {Contact: studioKey, Workspace: "studio", PersonName: "Sam"}}
	if got := m.peopleText(m.rooms[0]); got != "  · people: Sam (home), Sam (studio)" {
		t.Fatal(got)
	}
	choices := m.personChoiceMap(personLine{actionRemovePerson, "engineering"})
	if _, ok := choices["Sam"]; ok {
		t.Fatal("display name became a destination")
	}
	for machine, want := range map[string]string{"home": houseKey, "studio": studioKey} {
		if got := choices[machine]; got != want {
			t.Fatalf("%s resolved to %q, want %q", machine, got, want)
		}
	}
}
