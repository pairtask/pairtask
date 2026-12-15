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

// A tag for a remote member is sent naming its machine by key, stays a
// post to the whole room, and reads by the machine's name.
func TestRoomTagNamesTheRemoteMembersMachineByKey(t *testing.T) {
	m := tagModel(worker("home"))
	a := drafted(m, "@worker@home @local please look")
	if a.err != "" {
		t.Fatalf("refused: %s", a.err)
	}
	if want := []string{"local", "worker@" + homeKey}; !slices.Equal(a.mentions, want) {
		t.Fatalf("mentions %v, want %v", a.mentions, want)
	}
	scope, err := a.scope()
	if err != nil || scope.To != protocol.Broadcast || scope.Room != "studio" {
		t.Fatalf("scope %+v, %v", scope, err)
	}
	if !m.draftBody() {
		t.Fatal("the text after the tags is the draft's body")
	}
	if text := m.audienceText(a); !strings.Contains(text, "@worker@home") || strings.Contains(text, homeKey) {
		t.Fatalf("hint %q", text)
	}
}

// A machine typed by its whole key names the same member.
func TestRoomTagTakesTheMachinesWholeKey(t *testing.T) {
	m := tagModel(worker("home"))
	a := drafted(m, "@worker@"+homeKey+" hello")
	if want := []string{"worker@" + homeKey}; a.err != "" || !slices.Equal(a.mentions, want) {
		t.Fatalf("mentions %v (%s), want %v", a.mentions, a.err, want)
	}
}

// Two machines called the same are offered, and tagged, by key only.
func TestRoomTagsKeepSameNamedMachinesApart(t *testing.T) {
	m := tagModel(worker("home"), protocol.RoomRemoteMember{Agent: "worker", Contact: studyKey, Workspace: "home"})
	if got, want := m.remoteTags(), []string{"worker@" + homeKey, "worker@" + studyKey}; !slices.Equal(got, want) {
		t.Fatalf("offered %v, want %v", got, want)
	}
	if a := drafted(m, "@worker@home hello"); !strings.Contains(a.err, "isn't in #studio") {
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

// With a partial member list the tag goes as typed, for the broker to
// read; a member it can place still goes by key.
func TestRoomTagWithAPartialListIsLeftToTheBroker(t *testing.T) {
	m := tagModel(worker("home"))
	m.rooms[0].MembersTruncated = true
	a := drafted(m, "@tester@study @worker@home hello")
	if want := []string{"tester@study", "worker@" + homeKey}; a.err != "" || !slices.Equal(a.mentions, want) {
		t.Fatalf("mentions %v (%s), want %v", a.mentions, a.err, want)
	}
}

// Outside a room an @agent@machine word is no mention, as before: it is
// written in that machine's tab.
func TestMachineTagsStayOutOfOtherTabs(t *testing.T) {
	m := tagModel(worker("home"))
	m.conv.selected = viewKey{}
	a := drafted(m, "@worker@home hello")
	if a.err == "" || len(a.mentions) != 0 {
		t.Fatalf("taken as a mention outside a room: %+v", a)
	}
}

// A stored mention reads by the machine's name while it is a member, and
// by a short key once it has left: never the whole key.
func TestStoredRoomTagReadsByNameThenShortKey(t *testing.T) {
	m := tagModel(worker("home"))
	id := "worker@" + homeKey
	if got := m.addressedIn("studio", []string{id, "local"}); got != " · addressed @worker@home @local" {
		t.Fatalf("member: %q", got)
	}
	m.rooms[0].RemoteMembers = nil
	if got := m.addressedIn("studio", []string{id}); got != " · addressed @worker@"+protocol.ShortKey(homeKey) {
		t.Fatalf("left: %q", got)
	}
	if got := m.addressedIn("", []string{"a@b"}); got != " · addressed @a@b" {
		t.Fatalf("outside a room: %q", got)
	}
}
