package chat

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/pairtask/pairtask/internal/protocol"
)

// membersModel is hostedModel, connected, whose room "studio" here has an
// agent online, one offline, and an agent and a person of the machine home.
func membersModel() *Model {
	m := hostedModel()
	m.conn = Connected
	m.agents.list = []protocol.AgentPresence{{AgentID: "alpha"}}
	for i := range m.rooms {
		if m.rooms[i].ID == "studio" {
			m.rooms[i] = protocol.RoomInfo{ID: "studio", Members: []string{"alpha", "worker"}, MembersTotal: 2,
				RemoteMembers: []protocol.RoomRemoteMember{{Agent: "builder", Contact: homeKey, Workspace: "home"}}, RemoteMembersTotal: 1,
				People: []protocol.RoomPerson{{Contact: homeKey, Workspace: "home", PersonName: "Sam Lee"}}, PeopleTotal: 1}
		}
	}
	m.refreshDirectory()
	return m
}

func membersShown(t *testing.T, m *Model) string {
	t.Helper()
	if m.panel == nil || m.panel.kind != panelMembers {
		t.Fatalf("no member list: %+v, status %q", m.panel, m.status)
	}
	return ansi.Strip(strings.Join(m.memberRows(), "\n"))
}

// rowHas: one row holds all the words.
func rowHas(t *testing.T, shown string, words ...string) {
	t.Helper()
	if !slices.ContainsFunc(strings.Split(shown, "\n"), func(row string) bool {
		return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(row, w) })
	}) {
		t.Errorf("no row with %q in:\n%s", words, shown)
	}
}

func TestMembersListsEveryoneInTheRoomsTab(t *testing.T) {
	m := membersModel()
	m.selectView(roomKey("studio"))
	m.runCommand("members", "")
	shown := membersShown(t, m)
	rowHas(t, shown, "Members of #studio", "5 members")
	rowHas(t, shown, "●", "alpha", "online")
	rowHas(t, shown, "○", "worker", "offline")
	rowHas(t, shown, "you", "host")
	rowHas(t, shown, "builder", "home")
	rowHas(t, shown, "Sam Lee", "home")
}

func TestRoomsNameMembersWorksFromAnywhere(t *testing.T) {
	m := membersModel()
	m.selectView(viewKey{})
	m.runCommand("rooms", "studio members")
	rowHas(t, membersShown(t, m), "Members of #studio")
	if m.conv.selected != (viewKey{}) {
		t.Errorf("looking at a room's members opened %+v", m.conv.selected)
	}
}

// A partial list of who is connected can't say that someone is offline.
func TestMembersNeverGuessesOffline(t *testing.T) {
	m := membersModel()
	m.agents.partial = true
	m.runCommand("rooms", "studio members")
	shown := membersShown(t, m)
	rowHas(t, shown, "worker", "unknown")
	rowHas(t, shown, "alpha", "online")
}

func TestMembersOfARoomOnAnotherMachine(t *testing.T) {
	m := membersModel()
	hostedWithAgents(t, m, `[{"room":"studio","gen":1}]`, teamMembers)
	m.runCommand("rooms", "studio@home members")
	shown := membersShown(t, m)
	rowHas(t, shown, "Members of #studio · home")
	rowHas(t, shown, "alpha", "online")
	rowHas(t, shown, "you")
	rowHas(t, shown, "host doesn't tell who else")
	if strings.Contains(shown, "builder") {
		t.Error("the room of the same name here was shown")
	}
	m.panel = nil
	m.selectView(m.listedTab(homeKey, "studio"))
	m.runCommand("members", "")
	rowHas(t, membersShown(t, m), "Members of #studio · home")
}

// Looking never makes a room, and /members alone needs a room's tab.
func TestMembersRefusals(t *testing.T) {
	for _, tc := range []struct{ command, arg, want string }{
		{"members", "", "works in a room's tab"},
		{"rooms", "nowhere members", "no room #nowhere here"},
		{"rooms", "nowhere@home members", "nowhere"},
	} {
		m := membersModel()
		m.selectView(viewKey{})
		if cmd := m.runCommand(argument(tc.command), argument(tc.arg)); cmd != nil {
			t.Errorf("/%s %s sent a request", tc.command, tc.arg)
		}
		if m.panel != nil || !strings.Contains(m.status, tc.want) {
			t.Errorf("/%s %s: panel %+v, status %q", tc.command, tc.arg, m.panel, m.status)
		}
	}
}

// The rows follow a theme change: none keeps a style from before it.
func TestMembersFollowTheTheme(t *testing.T) {
	m := membersModel()
	m.runCommand("rooms", "studio members")
	dark := strings.Join(m.memberRows(), "\n")
	applyTheme(lightPalette)
	defer applyTheme(darkPalette)
	light := strings.Join(m.memberRows(), "\n")
	if ansi.Strip(dark) != ansi.Strip(light) {
		t.Fatal("the theme changed the words")
	}
	was := strings.Split(dark, "\n")
	for i, row := range strings.Split(light, "\n") {
		if strings.Contains(row, "●") && row == was[i] {
			t.Errorf("row kept the dark look: %q", ansi.Strip(row))
		}
	}
}

// Names that differ only past the column stay whole, with what is known of
// them below.
func TestMembersKeepLongNamesWhole(t *testing.T) {
	m := membersModel()
	first, second := "pairtask-workspace-implementation-agent-a", "pairtask-workspace-implementation-agent-b"
	machine := "the-build-machine-in-the-back-office"
	r := &m.rooms[slices.IndexFunc(m.rooms, func(r protocol.RoomInfo) bool { return r.ID == "studio" })]
	r.Members = []string{first, second}
	r.RemoteMembers[0].Agent, r.RemoteMembers[0].Workspace = first, machine
	m.runCommand("rooms", "studio members")
	shown := membersShown(t, m)
	rowHas(t, shown, "○", first)
	rowHas(t, shown, "○", second)
	rowHas(t, shown, "   offline")
	rowHas(t, shown, machine+"  ")
}

// A partial list is no proof that a room, or a membership, isn't there.
func TestMembersNeverDeniesWhatAPartialListLeavesOut(t *testing.T) {
	says := func(m *Model, name string, wants string) {
		t.Helper()
		m.status = ""
		m.runCommand("rooms", argument(name+" members"))
		if !strings.Contains(m.status, wants) || m.panel != nil {
			t.Errorf("%s: %q, panel %+v; want %q", name, m.status, m.panel, wants)
		}
	}
	m := membersModel()
	says(m, "omitted", "no room #omitted here")
	m.roomsCut = true
	says(m, "omitted", "partial")

	hostedWithAgents(t, m, "[]", "[]")
	says(m, "omitted@home", "you aren't in #omitted")
	list := m.hosted[homeKey]
	list.Truncated = true
	m.hosted[homeKey] = list
	says(m, "omitted@home", "missing or partial")
	delete(m.hosted, homeKey)
	says(m, "omitted@home", "missing or partial")
}

// An open list of a room on another machine, as later listings come: a cut
// or missing one leaves the membership unknown; a complete one, another
// generation or a new pairing ends it.
func TestOpenMembersOfAHostedRoomAsListingsChange(t *testing.T) {
	const unknown, ended = "doesn't know who is in it now", "earlier membership"
	list := func(pairing int64, gen uint64) protocol.HostedRoomList {
		l := protocol.HostedRoomList{Contact: homeKey, Pairing: pairing}
		if gen != 0 {
			l.Rooms = []protocol.HostedRoom{{Room: "studio", Gen: gen}}
		}
		return l
	}
	cut := func(l protocol.HostedRoomList) protocol.HostedRoomList {
		l.Truncated = true
		return l
	}
	for name, tc := range map[string]struct {
		lists   []protocol.HostedRoomList
		pairing int64
		want    string
	}{
		"cut":                   {[]protocol.HostedRoomList{cut(list(3, 0))}, 3, unknown},
		"missing":               {nil, 3, unknown},
		"complete, not in it":   {[]protocol.HostedRoomList{list(3, 0)}, 3, ended},
		"cut, another member":   {[]protocol.HostedRoomList{cut(list(3, 2))}, 3, ended},
		"cut, in a new pairing": {[]protocol.HostedRoomList{cut(list(4, 0))}, 4, ended},
		"cut, still listed":     {[]protocol.HostedRoomList{cut(list(3, 1))}, 3, "FROM THIS MACHINE"},
	} {
		t.Run(name, func(t *testing.T) {
			m := membersModel()
			hostedWithAgents(t, m, `[{"room":"studio","gen":1}]`, "[]")
			m.runCommand("rooms", "studio@home members")
			for i := range m.pairing.snapshot.Contacts {
				m.pairing.snapshot.Contacts[i].PairingEpoch = tc.pairing
			}
			m.keepHosted(tc.lists)
			m.refreshDirectory()
			rowHas(t, membersShown(t, m), tc.want)
		})
	}
}
