package chat

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// fourNames is a machine with a different name of each kind.
func fourNames(key string) protocol.PairingContactView {
	return protocol.PairingContactView{IdentityKey: key, Confirmed: true, LocalName: "my-mac", GivenName: "Office Mac", MachineName: "signed-mac", Name: "paired-mac"}
}

// namesModel has the machine with four names, and another called other.
func namesModel(other string) *Model {
	m := tagModel(protocol.RoomRemoteMember{Agent: "worker", Contact: homeKey, Workspace: "my-mac"})
	m.pairing.snapshot.Contacts = []protocol.PairingContactView{fourNames(homeKey), {IdentityKey: studyKey, Confirmed: true, MachineName: other}}
	return m
}

// takers are the ways a typed name picks a machine, each with the key it
// picks, "" when refused.
var takers = map[string]func(m *Model, name string) string{
	"review":            func(m *Model, name string) string { key, _ := m.pairedWorkspace(pairedName(name)); return string(key) },
	"repair and unpair": func(m *Model, name string) string { c, _ := m.namedContact(name); return c.IdentityKey },
	"consent":           func(m *Model, name string) string { key, _ := m.resolveConsentContact(consentName(name)); return key },
	"tag in the Square": func(m *Model, name string) string { c, _ := m.remoteContact(name); return c.IdentityKey },
	"room or check":     func(m *Model, name string) string { return m.machineNamed(name) },
	"tag anywhere":      func(m *Model, name string) string { return m.machineCalled(name) },
}

// Every command takes any name a screen may show, and a full key.
func TestCommandsTakeEveryNameOfAMachine(t *testing.T) {
	m := namesModel("elsewhere")
	for taker, key := range takers {
		for _, name := range []string{"my-mac", "Office Mac", "signed-mac", "paired-mac", homeKey} {
			if got := key(m, name); got != homeKey {
				t.Errorf("%s: %q picked %q", taker, name, got)
			}
		}
	}
}

// A name two machines share is refused, whatever kind of name it is to
// either; the full key still names its machine.
func TestCommandsRefuseANameTwoMachinesShare(t *testing.T) {
	for _, name := range []string{"my-mac", "Office Mac", "signed-mac", "paired-mac"} {
		m := namesModel(name)
		for taker, key := range takers {
			if got := key(m, name); got != "" {
				t.Errorf("%s: shared %q picked %q", taker, name, got)
			}
			if got := key(m, homeKey); got != homeKey {
				t.Errorf("%s: the key picked %q", taker, got)
			}
		}
	}
}

// In a room a tag takes the names too, and is sent by key.
func TestRoomTagTakesEveryNameOfTheMachine(t *testing.T) {
	m := namesModel("elsewhere")
	for _, name := range []string{"my-mac", "Office-Mac", "signed-mac", "paired-mac"} {
		wantMentions(t, sent(t, m, "@worker@"+name+" hello"), "worker@"+homeKey)
	}
}

// A shared name is refused in a room though only one of the machines is
// in it, and with a cut list too; the picker offers the key instead.
func TestRoomTagRefusesASharedNameBeforeLookingAtTheRoom(t *testing.T) {
	m := namesModel("my-mac")
	for _, cut := range []bool{false, true} {
		setRemoteListing(t, m, 1, cut)
		if a := drafted(m, "@worker@my-mac hello"); !strings.Contains(a.err, "names more than one paired machine") {
			t.Errorf("cut %v: %+v", cut, a)
		}
	}
	if got, want := m.guests(m.conv.selected).tags(), []string{"worker@" + homeKey}; !slices.Equal(got, want) {
		t.Fatalf("offered %v, want %v", got, want)
	}
}

// A machine unpaired here gives its name back to the one paired again.
func TestAnUnpairedMachineNoLongerAnswersToATag(t *testing.T) {
	m := namesModel("signed-mac")
	unpaired := time.Now()
	m.pairing.snapshot.Contacts[1].UnpairedAt = &unpaired
	if got := m.machineCalled("signed-mac"); got != homeKey {
		t.Fatalf("picked %q", got)
	}
}

// /rooms ROOM add takes any name and sends the key; a shared one is refused.
func TestRoomAddTakesEveryNameAndSendsTheKey(t *testing.T) {
	m := namesModel("elsewhere")
	req, ok := m.memberRequest(roomChange{protocol.RoomOpAdd, "add", "studio"}, "@tester@signed-mac")
	if got, want := []string{req.ContactKey, req.Workspace}, []string{homeKey, ""}; !ok || !slices.Equal(got, want) {
		t.Fatalf("%v %v, want %v", got, ok, want)
	}
	m = namesModel("signed-mac")
	if cmd := m.roomMembersCommand([]string{"add", "studio", "@tester@signed-mac"}); cmd != nil {
		t.Fatal("a shared name sent a change")
	}
	if !strings.Contains(m.status, "names more than one paired machine") {
		t.Fatalf("status %q", m.status)
	}
}
