package chat

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

// This is also the wire shape the Desktop rooms command receives.
func hostedWithAgents(t *testing.T, m *Model, people, agents string) {
	t.Helper()
	var list protocol.HostedRoomList
	if err := json.Unmarshal([]byte(`{"pairing":3,"rooms":`+people+`,"agent_rooms":`+agents+`}`), &list); err != nil {
		t.Fatal(err)
	}
	list.Contact = homeKey
	m.keepHosted([]protocol.HostedRoomList{list})
	m.refreshDirectory()
}

const teamMembers = `[{"room":"studio","agents":["alpha","worker"]}]`

func TestHostedAgentsSelectedRoomTracksChangesWithoutDuplicates(t *testing.T) {
	m := hostedModel()
	hostedWithAgents(t, m, "[]", teamMembers)
	m.openNamed("studio@home")
	check := func(want int) {
		t.Helper()
		n := 0
		for _, it := range m.navItems() {
			if it.key.isHosted() && it.key.room == "studio" && it.key.contact == homeKey {
				n++
			}
		}
		if n != want {
			t.Fatalf("want %d hosted rows, got %d: %+v", want, n, m.conv.order)
		}
	}
	check(1)
	hostedWithAgents(t, m, `[{"room":"studio","gen":7}]`, teamMembers)
	check(1)
	hostedWithAgents(t, m, "[]", teamMembers)
	check(1)
	hostedWithAgents(t, m, "[]", "[]")
	check(0)
}

func TestHostedAgentsCannotReadOrAcknowledgeThePersonsThread(t *testing.T) {
	m := hostedModel()
	hostedWithAgents(t, m, "[]", teamMembers)
	m.openNamed("studio@home")
	k := m.conv.selected
	v := protocol.ContactMessageView{ID: "prior", Room: "studio", PairingEpoch: 3, Direction: "in", Cursor: 1}
	thread := m.contacts.thread(homeKey)
	thread.rows[rowKey(v)] = v
	if !k.isHosted() || m.inHostedRoom(k, v) || len(m.tabRows(k, thread)) != 0 || m.hostedUnread(k) != 0 {
		t.Fatal("agent-only view included the person's prior thread")
	}
	if len(m.tabLines(k).spans) != 0 || len(m.shownReads(homeKey)) != 0 {
		t.Fatal("agent-only view marked a message as shown")
	}
}

func TestHostedAgentsInPanelAndSidebar(t *testing.T) {
	m := hostedModel()
	m.rooms[0].Members = []string{"local"}
	hostedWithAgents(t, m, "[]", teamMembers)
	rows := ansi.Strip(strings.Join(m.roomRows(), "\n"))
	for _, term := range []string{"#studio", "you (host)", "local", "@home", "@alpha", "@worker", "/rooms open studio@home"} {
		if !strings.Contains(rows, term) {
			t.Fatalf("missing %q in %s", term, rows)
		}
	}
	if !slices.Contains(m.conv.order, roomKey("studio")) {
		t.Fatal("lost the local namesake")
	}
	var jumps []int
	for _, it := range m.navItems() {
		if it.key.isHosted() && it.key.room == "studio" && it.key.contact == homeKey {
			if !strings.Contains(it.aside, "@home") {
				t.Fatalf("no host label %q", it.aside)
			}
			jumps = append(jumps, it.num)
		}
	}
	if len(jumps) != 1 {
		t.Fatalf("want exactly one hosted studio entry, got %v", jumps)
	}
	m.jumpNav(jumps[0])
	tab := m.conv.selected
	if !tab.isHosted() || !m.current(tab) {
		t.Fatalf("jump selected %+v", tab)
	}
	if !strings.Contains(m.contactHint(tab), "Agents only") || strings.Contains(strings.Join(m.roomHints(), " "), "/rooms post") {
		t.Fatal("composer or help implies the agent tab can post")
	}
	m.selectView(allKey)
	m.openNamed("studio@home")
	if m.conv.selected != tab {
		t.Fatalf("open selected %+v, wanted %+v", m.conv.selected, tab)
	}
}

func TestHostedAgentsNeverGrantPersonalMembership(t *testing.T) {
	m := hostedModel()
	hostedWithAgents(t, m, "[]", teamMembers)
	m.openNamed("studio@home")
	k := m.conv.selected
	if !k.isHosted() {
		t.Fatal("no agent room tab")
	}
	if _, ok := m.shownMembership(k, "studio"); ok {
		t.Fatal("agent list became a personal leave")
	}
	if len(m.hostedRooms(k)) != 0 {
		t.Fatal("offered agent room as personal post target")
	}
	m.compose.editor.SetValue("don't send")
	if cmd := m.hostedSubmit(k); cmd != nil || m.contacts.send != nil {
		t.Fatal("sent as a person from an agent room")
	}
	if cmd := m.roomPostCommand(roomPostLine{room: "studio", text: "send"}); cmd != nil {
		t.Fatal("slash post from an agent room")
	}
	if cmd := m.leaveHostedCommand([]string{"leave", "studio"}); cmd != nil {
		t.Fatal("personal leave from an agent room")
	}
	if cmd := m.leaveHostedCommand([]string{"leave", "studio", "@worker"}); cmd != nil {
		t.Fatal("informational tab allowed changing agent membership")
	}
	hostedWithAgents(t, m, `[{"room":"studio","gen":5}]`, teamMembers)
	if got := m.hostedViews(); len(got) != 1 || got[0].hostGen != 5 {
		t.Fatalf("expected one personal tab after add, got %+v", got)
	}
	if m.current(k) {
		t.Fatal("agent-only tab gained personal rights")
	}
	if cmd := m.hostedSubmit(k); cmd != nil || m.contacts.send != nil {
		t.Fatal("old tab permitted posting after add")
	}
	if m.conv.selected != k || m.compose.editor.Value() != "don't send" {
		t.Fatal("an invitation moved the draft into a writable tab")
	}
}

func TestHostedAgentsAreCombinedAndForgotten(t *testing.T) {
	m := hostedModel()
	hostedWithAgents(t, m, `[{"room":"studio","gen":1}]`, teamMembers)
	rows := ansi.Strip(strings.Join(m.hostedRows(), "\n"))
	if strings.Count(rows, "/rooms open studio@home") != 1 || !strings.Contains(rows, "@alpha") || !strings.Contains(rows, "you") {
		t.Fatalf("missing or duplicate membership in %q", rows)
	}
	person := m.hostedTab(homeKey, "studio")
	hostedWithAgents(t, m, "[]", teamMembers)
	if m.current(person) || len(m.hostedViews()) != 1 {
		t.Fatal("person removal must leave only agent visibility")
	}
	m.pairing.snapshot.Contacts[0].PairingEpoch++
	if len(m.hostedViews()) != 0 {
		t.Fatal("agent room crossed pairings")
	}
	m.pairing.snapshot.Contacts[0].PairingEpoch--
	m.pairing.snapshot.Contacts[0].Confirmed = false
	if len(m.hostedViews()) != 0 {
		t.Fatal("shown without a confirmed pairing")
	}
	m.pairing.snapshot.Contacts[0].Confirmed = true
	hostedWithAgents(t, m, "[]", "[]")
	if len(m.hostedViews()) != 0 || len(m.hostedRows()) != 0 {
		t.Fatal("room still present after last removal")
	}
}
