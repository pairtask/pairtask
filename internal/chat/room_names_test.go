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
	if choices["Sam"] != "" || choices["home"] != houseKey || choices["studio"] != studioKey {
		t.Fatal(choices)
	}
}
