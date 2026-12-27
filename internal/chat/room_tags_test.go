package chat

import (
	"slices"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// tagModel is remoteModel in its room's tab, with a member here and the
// remote members given, on a broker that carries tags.
func tagModel(remote ...protocol.RoomRemoteMember) *Model {
	m := remoteModel("home", "study")
	m.session.Capabilities = protocol.SessionCapabilities
	m.rooms = []protocol.RoomInfo{{ID: "studio", Members: []string{"local"}, MembersTotal: 1, RemoteMembers: remote}}
	m.conv.selected = roomKey("studio")
	return m
}

func worker(label string) protocol.RoomRemoteMember {
	return protocol.RoomRemoteMember{Agent: "worker", Contact: homeKey, Workspace: label}
}

func drafted(m *Model, draft string) audience {
	m.compose.editor.SetValue(draft)
	return m.resolveAudience()
}

// sent is the draft's audience, which must be sendable.
func sent(t *testing.T, m *Model, draft string) audience {
	t.Helper()
	a := drafted(m, draft)
	if a.err != "" {
		t.Fatalf("%q refused: %s", draft, a.err)
	}
	return a
}

func wantMentions(t *testing.T, a audience, want ...string) {
	t.Helper()
	if !slices.Equal(a.mentions, want) {
		t.Fatalf("mentions %v, want %v", a.mentions, want)
	}
}

// In a room the @ picker offers its remote members too, as agent@machine.
func TestRoomPickerOffersRemoteMembers(t *testing.T) {
	m := tagModel(worker("home"), protocol.RoomRemoteMember{Agent: "tester", Contact: studyKey, Workspace: "study"})
	if got, want := m.mentionCandidates(""), []string{"local", "tester@study", "worker@home"}; !slices.Equal(got, want) {
		t.Fatalf("offered %v, want %v", got, want)
	}
	if got, want := m.mentionCandidates("worker@h"), []string{"worker@home"}; !slices.Equal(got, want) {
		t.Fatalf("for a fragment with its machine: %v, want %v", got, want)
	}
	m.compose.editor.SetValue("@worker@home @")
	if got, want := m.mentionCandidates(""), []string{"local", "tester@study"}; !slices.Equal(got, want) {
		t.Fatalf("after one is named: %v, want %v", got, want)
	}
}

// A tag for a remote member is sent naming its machine by key.
func TestRoomTagNamesTheRemoteMembersMachineByKey(t *testing.T) {
	m := tagModel(worker("home"))
	a := sent(t, m, "@worker@home @local please look")
	wantMentions(t, a, "local", "worker@"+homeKey)
	if !m.draftBody() {
		t.Fatal("the text after the tags is the draft's body")
	}
}

// A tagged post still goes to the whole room.
func TestRoomTagKeepsTheRoomsAudience(t *testing.T) {
	scope, err := sent(t, tagModel(worker("home")), "@worker@home please look").scope()
	if err != nil {
		t.Fatal(err)
	}
	if got := scope.To + " #" + scope.Room; got != "* #studio" {
		t.Fatalf("goes to %q", got)
	}
}

// The hint line reads the tag by the machine's name, never its key.
func TestRoomTagHintReadsByMachineName(t *testing.T) {
	m := tagModel(worker("home"))
	text := plainSegments(m.audienceSegments(sent(t, m, "@worker@home please look")))
	if !strings.HasSuffix(text, " · addressed @worker@home") {
		t.Fatalf("hint %q", text)
	}
}

// A machine typed by its whole key names the same member.
func TestRoomTagTakesTheMachinesWholeKey(t *testing.T) {
	m := tagModel(worker("home"))
	wantMentions(t, sent(t, m, "@worker@"+homeKey+" hello"), "worker@"+homeKey)
}

// Two machines called the same are offered, and tagged, by key only.
func TestRoomTagsKeepSameNamedMachinesApart(t *testing.T) {
	m := tagModel(worker("home"), protocol.RoomRemoteMember{Agent: "worker", Contact: studyKey, Workspace: "home"})
	if got, want := m.guests(m.conv.selected).tags(), []string{"worker@" + homeKey, "worker@" + studyKey}; !slices.Equal(got, want) {
		t.Fatalf("offered %v, want %v", got, want)
	}
	if a := drafted(m, "@worker@home hello"); !strings.Contains(a.err, "names more than one paired machine") {
		t.Fatalf("a shared name must not pick a machine: %+v", a)
	}
}

// A tag for an agent that isn't a remote member is refused before
// sending, with how to add it.
func TestRoomTagOutsideTheRoomIsRefusedWithTheNextStep(t *testing.T) {
	m := tagModel(worker("home"))
	a := drafted(m, "@tester@study hello")
	if want := "tester@study isn't in #studio; add it with /rooms studio add @tester@study"; a.err != want {
		t.Fatalf("got %q, want %q", a.err, want)
	}
}

// With a partial member list the broker says who is in the room; the tag
// still names its machine by key.
func TestRoomTagWithAPartialListIsLeftToTheBroker(t *testing.T) {
	m := tagModel(worker("home"))
	m.rooms[0].MembersTruncated = true
	wantMentions(t, sent(t, m, "@tester@study @worker@home hello"), "tester@"+studyKey, "worker@"+homeKey)
}

// Outside a room an @agent@machine word is no mention, as before: it is
// written in that machine's tab.
func TestMachineTagsStayOutOfOtherTabs(t *testing.T) {
	m := tagModel(worker("home"))
	m.conv.selected = viewKey{}
	if a := drafted(m, "@worker@home hello"); a.err == "" {
		t.Fatalf("taken as a mention outside a room: %+v", a)
	}
}

// A stored mention reads by the machine's name while it is a member, and
// by a short key once it has left: never the whole key.
func TestStoredRoomTagReadsByNameThenShortKey(t *testing.T) {
	m := tagModel(worker("home"))
	id, studio := "worker@"+homeKey, roomKey("studio")
	if got := m.addressedIn(studio, []string{id, "local"}); got != " · addressed @worker@home @local" {
		t.Fatalf("member: %q", got)
	}
	m.rooms[0].RemoteMembers = nil
	if got := m.addressedIn(studio, []string{id}); got != " · addressed @worker@"+protocol.ShortKey(homeKey) {
		t.Fatalf("left: %q", got)
	}
	if got := m.addressedIn(viewKey{}, []string{"a@b"}); got != " · addressed @a@b" {
		t.Fatalf("outside a room: %q", got)
	}
}
