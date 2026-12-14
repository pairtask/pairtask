package chat

import (
	"slices"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

const (
	homeKey  = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	studyKey = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
)

// remoteModel has one room and two paired machines, each sharing an agent.
func remoteModel(homeName, studyName string) *Model {
	m := New(Options{})
	m.rooms = []protocol.RoomInfo{{ID: "studio"}}
	m.pairing.snapshot = &protocol.PairingSnapshot{Contacts: []protocol.PairingContactView{
		{IdentityKey: homeKey, LocalName: homeName}, {IdentityKey: studyKey, LocalName: studyName}}}
	m.contacts.thread(homeKey).directory = []string{"worker"}
	m.contacts.thread(studyKey).directory = []string{"tester"}
	return m
}

func label(m *Model, key string) string {
	for _, c := range m.contactsNow() {
		if c.IdentityKey == key {
			return pickLabel(c)
		}
	}
	return ""
}

func TestRoomFirstLinesReadAsTheVerbFirstOnes(t *testing.T) {
	for line, want := range map[string][]string{
		"studio add @a @b":    {"add", "studio", "@a", "@b"},
		"studio remove @a":    {"remove", "studio", "@a"},
		"studio delete":       {"delete", "studio"},
		"studio offer design": {"offer", "design", "studio"},
		"studio":              {"studio"},
		"add studio @a":       {"add", "studio", "@a"},
		"groups":              {"groups"},
	} {
		if got := roomFirst(strings.Fields(line)); !slices.Equal(got, want) {
			t.Errorf("%q: got %v, want %v", line, got, want)
		}
	}
}

// Adding an agent the picker offered names its machine by key.
func TestAPickedAgentIsSentByItsMachinesKey(t *testing.T) {
	m := remoteModel("home", "study")
	word := "@worker@" + label(m, homeKey)
	a, _ := splitArgLine("rooms studio add ")
	if !slices.Contains(m.argumentCandidates(a), word) {
		t.Fatalf("%s not offered: %v", word, m.argumentCandidates(a))
	}
	req, ok := m.memberRequest(roomChange{protocol.RoomOpAdd, "add", "studio"}, word)
	if !ok {
		t.Fatal("refused")
	}
	if got := []string{req.ContactKey, req.Workspace, req.AgentID}; !slices.Equal(got, []string{homeKey, "", "worker"}) {
		t.Fatalf("contact, workspace, agent = %q", got)
	}
}

// When the label the picker offered now means another machine, nothing is
// sent to either.
func TestAPickWhoseLabelMovedIsRefused(t *testing.T) {
	m := remoteModel("home", "study")
	word := "@worker@" + label(m, homeKey)
	a, _ := splitArgLine("rooms studio add ")
	m.argumentCandidates(a)
	// The machines swap names; study now shares a worker too.
	m.pairing.snapshot.Contacts[0].LocalName, m.pairing.snapshot.Contacts[1].LocalName = "study", "home"
	m.contacts.thread(studyKey).directory = []string{"tester", "worker"}
	if _, ok := m.memberRequest(roomChange{protocol.RoomOpAdd, "add", "studio"}, word); ok {
		t.Fatal("a stale label was sent")
	}
}

// A word typed by hand is the machine it names now.
func TestATypedAgentIsTheMachineItNamesNow(t *testing.T) {
	m := remoteModel("home", "study")
	req, ok := m.memberRequest(roomChange{protocol.RoomOpAdd, "add", "studio"}, "@tester@"+label(m, studyKey))
	if !ok || req.ContactKey != studyKey {
		t.Fatalf("request %+v ok %v", req, ok)
	}
}

// Two machines with one label are offered by key.
func TestMachinesSharingALabelAreOfferedByKey(t *testing.T) {
	m := remoteModel("twin", "twin")
	a, _ := splitArgLine("rooms studio add ")
	got := m.argumentCandidates(a)
	for _, want := range []string{"@worker@" + homeKey, "@tester@" + studyKey} {
		if !slices.Contains(got, want) {
			t.Errorf("%s not offered: %v", want, got)
		}
	}
}

// A remote member left after it was added still removes by its key.
func TestAMemberAddedFromThePickerRemovesByKey(t *testing.T) {
	m := remoteModel("home", "study")
	word := "@worker@" + label(m, homeKey)
	a, _ := splitArgLine("rooms studio add ")
	m.argumentCandidates(a)
	m.rooms[0].RemoteMembers = []protocol.RoomRemoteMember{{Agent: "worker", Contact: homeKey, Workspace: label(m, homeKey)}}
	req, ok := m.memberRequest(roomChange{protocol.RoomOpRemove, "remove", "studio"}, word)
	if !ok || req.ContactKey != homeKey {
		t.Fatalf("request %+v ok %v", req, ok)
	}
}
