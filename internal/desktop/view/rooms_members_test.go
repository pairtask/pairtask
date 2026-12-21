package view

import (
	"encoding/json"
	"reflect"
	"testing"
)

// A machine's rooms say who of this machine is in each: you, and which of
// your agents. Only a room you are in yourself offers Leave.
func TestHostedRoomsSayWhoOfYoursIsIn(t *testing.T) {
	const key = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	hosted := `{"pairing":2,"rooms":[{"room":"team"}],"agent_rooms":[{"room":"design","agents":["agent-one","worker"]},{"room":"team","agents":["worker"]}],"agent_rooms_truncated":false}`
	var r roomsRead
	if err := json.Unmarshal([]byte(`{"list":{"rooms":[]},"hosted":`+hosted+`}`), &r); err != nil {
		t.Fatal(err)
	}
	got := hostedRows(r, key)
	want := []RoomRow{
		{Room: "design", Title: "#design", Host: key, Members: []string{"@agent-one", "@worker"}, Actions: []Action{}},
		{Room: "team", Title: "#team", Host: key, Members: []string{"You", "@worker"}, Actions: []Action{{ID: "leave:team", Label: "Leave…", Enabled: true}}},
	}
	if !reflect.DeepEqual(got, want) {
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		t.Fatalf("rows\n got %s\nwant %s", g, w)
	}
}
