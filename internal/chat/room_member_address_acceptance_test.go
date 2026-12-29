package chat

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func memberAddressModel(label string, enrolled bool) *Model {
	m := remoteModel(label, "study")
	m.transport = noRoomWrites{}
	m.baseline = true
	m.opts.Bounds.InFlight = 0 // observe every queued request without sending it
	m.agents.list = []protocol.AgentPresence{{AgentID: "claude-1"}}
	m.contacts.thread(homeKey).directory = []string{"claude-1", "remote-only"}
	if enrolled {
		m.rooms[0].Members = []string{"claude-1"}
		m.rooms[0].RemoteMembers = []protocol.RoomRemoteMember{{Agent: "claude-1", Contact: homeKey, Workspace: label}}
	}
	return m
}

func typeRoomMemberLine(m *Model, line string) {
	m.openCommandLine()
	for _, char := range line {
		m.Update(tea.KeyPressMsg{Code: char, Text: string(char)})
	}
}

func memberRequestAddress(req protocol.Message) [3]string {
	return [3]string{req.AgentID, req.ContactKey, req.Workspace}
}

// memberChange is the one room request a line should queue.
type memberChange struct{ op, agent, contact string }

func assertRoomMemberAddress(t *testing.T, m *Model, want memberChange) {
	t.Helper()
	if len(m.outbox) != 1 {
		addresses := make([][3]string, 0, len(m.outbox))
		for _, req := range m.outbox {
			addresses = append(addresses, memberRequestAddress(req))
		}
		t.Fatalf("want exactly one room request, got %d addresses: %q", len(addresses), addresses)
	}
	req := m.outbox[0]
	if got, wanted := [3]string{req.Type, req.RoomOp, req.Room}, [3]string{protocol.TypeOperatorRoom, want.op, "studio"}; got != wanted {
		t.Errorf("operation = %q, want %q", got, wanted)
	}
	if got, wanted := memberRequestAddress(req), [3]string{want.agent, want.contact, ""}; got != wanted {
		t.Errorf("address = %q, want %q", got, wanted)
	}
}

func TestRoomMemberEnterUsesOnlyTheCompletedLocalName(t *testing.T) {
	for _, tc := range []struct {
		line, op string
		enrolled bool
	}{
		{"rooms studio add @claude-1 ", protocol.RoomOpAdd, false},
		{"rooms add studio @claude-1 ", protocol.RoomOpAdd, false},
		{"rooms studio remove @claude-1 ", protocol.RoomOpRemove, true},
		{"rooms remove studio @claude-1 ", protocol.RoomOpRemove, true},
	} {
		t.Run(tc.line, func(t *testing.T) {
			m := memberAddressModel("work-mac", tc.enrolled)
			typeRoomMemberLine(m, tc.line)
			if p := m.compose.openPicker(PickerArgument); p != nil {
				t.Errorf("picker offers more members after a completed address: %q", p.items)
			}
			m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			assertRoomMemberAddress(t, m, memberChange{tc.op, "claude-1", ""})
		})
	}
}

func TestRoomMemberBareNameNeverCompletesToAnotherMachine(t *testing.T) {
	m := memberAddressModel("work-mac", true)
	typeRoomMemberLine(m, "rooms studio add @claude-1")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	assertRoomMemberAddress(t, m, memberChange{protocol.RoomOpAdd, "claude-1", ""})
}

// A name only another machine has is sent to neither: the line says how to
// name that agent in full. Naming it ours with @here is still possible.
func TestRoomMemberBareNameOnlyElsewhereAsksForTheMachine(t *testing.T) {
	m := memberAddressModel("work-mac", false)
	typeRoomMemberLine(m, "rooms studio add @remote-only")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	want := "no remote-only here, nobody added · did you mean @remote-only@work-mac?"
	if len(m.outbox) != 0 || m.status != want {
		t.Fatalf("sent %d, status %q, want %q", len(m.outbox), m.status, want)
	}
	if line := m.compose.cmd; line == nil || line.input.Value() != "rooms studio add @remote-only" {
		t.Fatal("the line isn't kept to be corrected")
	}
	m = memberAddressModel("work-mac", false)
	typeRoomMemberLine(m, "rooms studio add @remote-only@here")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	assertRoomMemberAddress(t, m, memberChange{protocol.RoomOpAdd, "remote-only", ""})
}

// A row chosen with an arrow is a choice, whatever was typed before it.
func TestRoomMemberArrowPicksTheOtherMachinesAgent(t *testing.T) {
	m := memberAddressModel("work-mac", false)
	typeRoomMemberLine(m, "rooms studio add @claude-1")
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	assertRoomMemberAddress(t, m, memberChange{protocol.RoomOpAdd, "claude-1", homeKey})
}

func TestRoomMemberMenuQualifiesBothMachines(t *testing.T) {
	for _, tc := range []struct {
		prefix, label, remote string
		enrolled              bool
	}{
		{"rooms studio add ", "work-mac", "work-mac", false},
		{"rooms add studio ", "work-mac", "work-mac", false},
		{"rooms studio remove ", "work-mac", "work-mac", true},
		{"rooms remove studio ", "work-mac", "work-mac", true},
		{"rooms studio add ", "here", homeKey, false},
	} {
		t.Run(tc.prefix+tc.label, func(t *testing.T) {
			m := memberAddressModel(tc.label, tc.enrolled)
			line, _ := splitArgLine(tc.prefix + "@claude-1")
			items := m.argumentCandidates(line)
			for _, name := range []string{"@claude-1@here", "@claude-1@" + tc.remote} {
				if !slices.Contains(items, name) {
					t.Errorf("picker missing %q in %q", name, items)
				}
			}
			if slices.Contains(items, "@claude-1") {
				t.Errorf("picker offers a bare address: %q", items)
			}
		})
	}
}

func TestRoomMemberExplicitHereIsLocalEvenWhenAPeerUsesThatName(t *testing.T) {
	for _, word := range []string{"@claude-1@here", "@claude-1@" + homeKey} {
		t.Run(word, func(t *testing.T) {
			m := memberAddressModel("here", false)
			typeRoomMemberLine(m, "rooms studio add "+word)
			m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			want := homeKey
			if strings.HasSuffix(word, "@here") {
				want = ""
			}
			assertRoomMemberAddress(t, m, memberChange{protocol.RoomOpAdd, "claude-1", want})
		})
	}
}

func TestRoomMemberTabThenEnterDoesNotAddAnotherAgent(t *testing.T) {
	m := memberAddressModel("work-mac", false)
	typeRoomMemberLine(m, "rooms studio add @cl")
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if len(m.outbox) != 0 {
		t.Fatal("Tab queued a room edit")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	assertRoomMemberAddress(t, m, memberChange{protocol.RoomOpAdd, "claude-1", ""})
}

func TestRoomMemberMayTypeTwoExplicitMachines(t *testing.T) {
	m := memberAddressModel("work-mac", false)
	typeRoomMemberLine(m, "rooms studio add @claude-1@here @claude-1@work-mac")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(m.outbox) != 2 {
		t.Fatalf("want two deliberate changes, got %d", len(m.outbox))
	}
	for i, want := range [][3]string{{"claude-1", "", ""}, {"claude-1", homeKey, ""}} {
		if got := memberRequestAddress(m.outbox[i]); got != want {
			t.Errorf("address %d = %q, want %q", i, got, want)
		}
	}
}

// A name only half typed never opens the room to another machine at once:
// Enter fills the line, and a second Enter runs it.
func TestRoomMemberEnterDoesNotImplicitlyPickAPairedPrefix(t *testing.T) {
	m := memberAddressModel("work-mac", false)
	typeRoomMemberLine(m, "rooms studio add @remote")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	type step struct {
		queued       int
		line, status string
	}
	want := step{0, "rooms studio add @remote-only@work-mac ", "remote-only is on work-mac · Enter again to add"}
	if got := (step{len(m.outbox), m.compose.cmd.input.Value(), m.status}); got != want {
		t.Fatalf("after one Enter %+v, want %+v", got, want)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	assertRoomMemberAddress(t, m, memberChange{protocol.RoomOpAdd, "remote-only", homeKey})
}

func TestRemoteAuthorDoesNotBecomeALocalRoomMemberChoice(t *testing.T) {
	m := memberAddressModel("work-mac", false)
	guestPost := protocol.Message{
		MessageID: "guest-post", Seq: 1, Room: "studio", From: "remote-only",
		To: protocol.Broadcast, Origin: protocol.OriginRemote,
		Remote: &protocol.Remote{Contact: homeKey, Sender: "remote-only"},
	}
	m.timeline.insert(newEntry(guestPost, "received", false))
	line, _ := splitArgLine("rooms studio add @remote")
	choices := m.argumentCandidates(line)
	if slices.Contains(choices, "@remote-only@here") {
		t.Errorf("a remote-only author is advertised as local: %q", choices)
	}
	if !slices.Contains(choices, "@remote-only@work-mac") {
		t.Errorf("qualified remote agent is missing: %q", choices)
	}
}

// The room's bar tells two members of one name apart.
func TestRoomBarNamesTheMachineOfBothNamesakes(t *testing.T) {
	m := memberAddressModel("work-mac", true)
	got := strings.Join(m.roomMemberNames(m.rooms[0]), ", ")
	if want := "claude-1@here, claude-1@work-mac, you"; got != want {
		t.Fatalf("members %q, want %q", got, want)
	}
}

func TestRoomMemberBareNameOfEnrolledGuestDoesNotCreateLocalMember(t *testing.T) {
	m := memberAddressModel("work-mac", false)
	m.rooms[0].RemoteMembers = []protocol.RoomRemoteMember{{Agent: "remote-only", Contact: homeKey, Workspace: "work-mac"}}
	typeRoomMemberLine(m, "rooms studio add @remote-only")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(m.outbox) != 0 {
		t.Fatalf("bare add of an existing guest queued address %q, want no request", memberRequestAddress(m.outbox[0]))
	}
}

func TestRoomBarDistinguishesNamesakeOnPeerNamedHere(t *testing.T) {
	m := memberAddressModel("here", true)
	names := m.roomMemberNames(m.rooms[0])
	if names[0] == names[1] {
		t.Fatalf("local and paired namesakes have the same roster label: %q", names)
	}
}

// Removing a name only the other machine's member has removes nobody, also
// when an agent here, outside the room, has that name.
func TestRoomMemberBareRemoveOfAGuestAsksForTheMachine(t *testing.T) {
	m := memberAddressModel("work-mac", true)
	m.rooms[0].Members = nil
	typeRoomMemberLine(m, "rooms studio remove @claude-1")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if want := "no claude-1 here, nobody removed · did you mean @claude-1@work-mac?"; len(m.outbox) != 0 || m.status != want {
		t.Fatalf("sent %d, status %q, want %q", len(m.outbox), m.status, want)
	}
}

// The answer names whom it added and where, each of a line's members.
func TestRoomMemberChangeSaysWhoAndWhere(t *testing.T) {
	m := memberAddressModel("work-mac", false)
	typeRoomMemberLine(m, "rooms studio add @claude-1 @claude-1@work-mac")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	for _, req := range m.outbox {
		m.roomResult(m.pending[req.RequestID], protocol.Message{Type: protocol.TypeOperatorRoomResult, RoomList: &protocol.RoomList{Rooms: m.rooms}})
	}
	if want := "added claude-1@here, claude-1@work-mac"; m.status != want {
		t.Fatalf("status %q, want %q", m.status, want)
	}
}

// A notice of two rows is one text: its first row, over the messages, isn't
// marked as cut when the second follows.
func TestNoticeOfTwoRowsIsNotMarkedAsCut(t *testing.T) {
	m := memberAddressModel("work-mac", false)
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 30})
	m.status = "no remote-only here, nobody added and the rest of this goes on the next row"
	m.view.following = true
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "the next row") || strings.Contains(view, "…\n") {
		t.Fatalf("notice cut:\n%s", view)
	}
}

func TestRoomMemberResultsPreserveSuccessBeforeRefusal(t *testing.T) {
	m := memberAddressModel("work-mac", false)
	typeRoomMemberLine(m, "rooms studio add @claude-1@here @remote-only@work-mac")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(m.outbox) != 2 {
		t.Fatalf("wanted two requests, got %d", len(m.outbox))
	}
	m.roomResult(m.pending[m.outbox[0].RequestID], protocol.Message{
		Type: protocol.TypeOperatorRoomResult, RoomList: &protocol.RoomList{Rooms: m.rooms},
	})
	m.roomResult(m.pending[m.outbox[1].RequestID], protocol.Message{
		Type: protocol.TypeError, Code: protocol.ErrRoomRemote, Detail: "that workspace is paused",
	})
	if !strings.Contains(m.status, "added claude-1@here") || !strings.Contains(m.status, "that workspace is paused") {
		t.Fatalf("partially successful add should report both outcomes, got %q", m.status)
	}
}

func TestRoomMemberResultForPeerNamedHereKeepsItsOwnIdentity(t *testing.T) {
	m := memberAddressModel("here", false)
	typeRoomMemberLine(m, "rooms studio add @remote-only@"+homeKey)
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	assertRoomMemberAddress(t, m, memberChange{protocol.RoomOpAdd, "remote-only", homeKey})
	m.roomResult(m.pending[m.outbox[0].RequestID], protocol.Message{
		Type: protocol.TypeOperatorRoomResult, RoomList: &protocol.RoomList{Rooms: m.rooms},
	})
	if m.status == "added remote-only@here" {
		t.Fatalf("guest added on %q reported as a local member: %q", homeKey, m.status)
	}
}
