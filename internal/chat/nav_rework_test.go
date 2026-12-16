package chat

import (
	"slices"
	"strconv"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A room on a paired machine sits under ROOMS as "# room @machine", not
// among the machines (#673).
func TestNavRoomOnAPairedMachineIsARoom(t *testing.T) {
	m := hostedModel()
	m.refreshDirectory()
	k := m.hostedTab(homeKey, "studio")
	i := slices.IndexFunc(m.navItems(), func(it navItem) bool { return it.key == k })
	if i < 0 {
		t.Fatalf("no nav row for %+v", k)
	}
	it := m.navItems()[i]
	c, _ := m.contact(homeKey)
	got := []string{strconv.Itoa(it.group), it.name, it.aside}
	if want := []string{strconv.Itoa(navRooms), "studio", "@" + navMachineName(c)}; !slices.Equal(got, want) {
		t.Fatalf("hosted room row %q, want %q", got, want)
	}
}

// A machine with no name anywhere is its short ID and "no name set"; a
// named one says nothing more.
func TestNavUnnamedMachineSaysSo(t *testing.T) {
	unnamed := protocol.PairingContactView{IdentityKey: "sha256:007c" + "66666666666666666666666666666666666666666666666666666666666"}
	if got := navMachineName(unnamed) + " " + unnamedAside(unnamed); got != "007c "+noNameSet {
		t.Fatalf("unnamed: %q %q", navMachineName(unnamed), unnamedAside(unnamed))
	}
	for _, c := range []protocol.PairingContactView{{Name: "studio"}, {LocalName: "desk"}} {
		if unnamedAside(c) != "" {
			t.Fatalf("named machine %+v marked unnamed", c)
		}
	}
}

// The owner beside a machine is left out when it is the operator's own,
// by person ID; another person's name stays.
func TestNavOwnerOnlyForOtherPeople(t *testing.T) {
	m := hostedModel()
	self := m.selfIdentity()
	m.spaceTabs.people = []protocol.SpacePerson{
		{Person: "p-me", Name: "Me", Workspaces: []protocol.SpaceWorkspace{{Workspace: self}, {Workspace: "sha256:mine"}}},
		{Person: "p-bob", Name: "Bob", Workspaces: []protocol.SpaceWorkspace{{Workspace: "sha256:bobs"}}},
	}
	if got := m.otherOwner("sha256:mine", "Me"); got != "" {
		t.Fatalf("own machine shows owner %q", got)
	}
	if got := m.otherOwner("sha256:bobs", "Bob"); got != "Bob" {
		t.Fatalf("other person's machine owner %q", got)
	}
}

// A host DIRECT PEERS lists already is one "+ name, above" line under its
// space, its agents with it; unshared agents are a count under their host.
func TestNavSpaceFoldsDirectPeersAndUnsharedAgents(t *testing.T) {
	space := navItem{kind: navConv, group: navSpaces, name: "Team"}
	direct := navItem{kind: navHost, depth: 2, key: contactKey("sha256:d"), name: "desk"}
	agent := navItem{kind: navAgent, depth: 4, key: direct.key, name: "claude"}
	other := navItem{kind: navHost, depth: 2, key: contactKey("sha256:o"), name: "studio"}
	out := listedAbove([]navItem{space, direct, agent, other}, map[viewKey]bool{direct.key: true})
	if names := []string{out[0].name, out[len(out)-1].name}; len(out) != 2 {
		t.Fatalf("rows %+v", out)
	} else if names[1] != "studio" {
		t.Fatalf("rows %+v", out)
	}
	if n := out[1].notes; len(n) != 1 || n[0].text != "+ desk, above" {
		t.Fatalf("notes %+v", n)
	}
	if got := unsharedWords(1) + "; " + unsharedWords(2); got != "1 agent not shared; 2 agents not shared" {
		t.Fatalf("unshared count words %q", got)
	}
}
