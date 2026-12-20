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
	hostedEqual(t, "informational tab", k.agentsOnly, true)
	hostedEqual(t, "no personal thread refresh", m.contactFollowUp() == nil, true)
	v := protocol.ContactMessageView{ID: "prior", Room: "studio", PairingEpoch: 3, Direction: "in", Cursor: 1}
	thread := m.contacts.thread(homeKey)
	thread.rows[rowKey(v)] = v
	hostedEqual(t, "personal messages", m.inHostedRoom(k, v), false)
	hostedEqual(t, "rows", len(m.tabRows(k, thread)), 0)
	hostedEqual(t, "unread", m.hostedUnread(k), 0)
	hostedEqual(t, "messages shown", len(m.tabLines(k).spans), 0)
	hostedEqual(t, "reads", len(m.shownReads(homeKey)), 0)
	thread.more, thread.oldest, thread.offset = true, 1, 7
	hostedEqual(t, "no paging", m.contactMove(-1) == nil, true)
	hostedEqual(t, "thread offset", thread.offset, 7)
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
	m.jumpNav(studioJump(t, m))
	tab := m.conv.selected
	hostedEqual(t, "agent room", tab.agentsOnly, true)
	hostedEqual(t, "current tab", m.current(tab), true)
	hostedEqual(t, "agent hint", strings.Contains(m.contactHint(tab), "Agents only"), true)
	hostedEqual(t, "post hint", strings.Contains(strings.Join(m.roomHints(), " "), "/rooms post"), false)
	m.selectView(allKey)
	m.openNamed("studio@home")
	hostedEqual(t, "same tab by name", m.conv.selected, tab)
}

func studioJump(t *testing.T, m *Model) int {
	t.Helper()
	var jumps []int
	for _, it := range m.navItems() {
		if it.key.contact != homeKey || it.key.room != "studio" {
			continue
		}
		hostedEqual(t, "host label", strings.Contains(it.aside, "@home"), true)
		jumps = append(jumps, it.num)
	}
	if len(jumps) != 1 {
		t.Fatalf("want exactly one hosted studio entry, got %v", jumps)
	}
	return jumps[0]
}

func TestHostedAgentsNeverGrantPersonalMembership(t *testing.T) {
	m := hostedModel()
	hostedWithAgents(t, m, "[]", teamMembers)
	m.openNamed("studio@home")
	k := m.conv.selected
	hostedEqual(t, "agent room", k.agentsOnly, true)
	_, ok := m.shownMembership(k, "studio")
	hostedEqual(t, "personal leave", ok, false)
	hostedEqual(t, "personal targets", len(m.hostedRooms(k)), 0)
	m.compose.editor.SetValue("don't send")
	hostedEqual(t, "no submit", m.hostedSubmit(k) == nil, true)
	hostedEqual(t, "no send queued", m.contacts.send == nil, true)
	hostedEqual(t, "no post", m.roomPostCommand(roomPostLine{room: "studio", text: "send"}) == nil, true)
	hostedEqual(t, "no leave", m.leaveHostedCommand([]string{"leave", "studio"}) == nil, true)
	hostedEqual(t, "no agent change", m.leaveHostedCommand([]string{"leave", "studio", "@worker"}) == nil, true)
}

func TestHostedAgentsInvitationCannotPromoteADraft(t *testing.T) {
	m := hostedModel()
	hostedWithAgents(t, m, "[]", teamMembers)
	m.openNamed("studio@home")
	k := m.conv.selected
	m.compose.editor.SetValue("don't send")
	hostedWithAgents(t, m, `[{"room":"studio","gen":5}]`, teamMembers)
	if got := m.hostedViews(); len(got) != 1 || got[0].hostGen != 5 {
		t.Fatalf("expected one personal tab after add, got %+v", got)
	}
	hostedEqual(t, "old tab active", m.current(k), false)
	hostedEqual(t, "no post", m.hostedSubmit(k) == nil, true)
	hostedEqual(t, "no send queued", m.contacts.send == nil, true)
	hostedEqual(t, "draft destination", m.conv.selected, k)
	hostedEqual(t, "draft preserved", m.compose.editor.Value(), "don't send")
}

func TestHostedAgentsAreCombinedAndForgotten(t *testing.T) {
	m := hostedModel()
	hostedWithAgents(t, m, `[{"room":"studio","gen":1}]`, teamMembers)
	rows := ansi.Strip(strings.Join(m.hostedRows(), "\n"))
	hostedEqual(t, "one command", strings.Count(rows, "/rooms open studio@home"), 1)
	hostedEqual(t, "both memberships", strings.Contains(rows, "you, @alpha, @worker"), true)
	person := m.hostedTab(homeKey, "studio")
	hostedWithAgents(t, m, "[]", teamMembers)
	hostedEqual(t, "person active after removal", m.current(person), false)
	hostedEqual(t, "still listed for agents", len(m.hostedViews()), 1)
	m.pairing.snapshot.Contacts[0].PairingEpoch++
	hostedEqual(t, "after re-pair", len(m.hostedViews()), 0)
	m.pairing.snapshot.Contacts[0].PairingEpoch--
	m.pairing.snapshot.Contacts[0].Confirmed = false
	hostedEqual(t, "before confirmation", len(m.hostedViews()), 0)
	m.pairing.snapshot.Contacts[0].Confirmed = true
	hostedWithAgents(t, m, "[]", "[]")
	hostedEqual(t, "tabs after last removal", len(m.hostedViews()), 0)
	hostedEqual(t, "rows after last removal", len(m.hostedRows()), 0)
}
