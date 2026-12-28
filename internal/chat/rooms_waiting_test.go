package chat

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/pairtask/pairtask/internal/protocol"
)

// at is a time today, or some days ago, at 13:40.
func at(daysAgo int) *time.Time {
	now := time.Now()
	t := time.Date(now.Year(), now.Month(), now.Day()-daysAgo, 13, 40, 0, 0, time.Local)
	return &t
}

func tagsIn(room string, tags int, agents ...string) protocol.RoomWaiting {
	r := protocol.RoomWaiting{Room: room, Tags: tags, Since: at(0), Through: 9}
	for _, a := range agents {
		r.By = append(r.By, protocol.RoomTagger{Agent: a})
	}
	return r
}

// waitingFor is hostedModel in its agent's conversation with rooms waiting.
func waitingFor(rooms ...protocol.RoomWaiting) *Model {
	m := hostedModel()
	m.session.Capabilities = append(slices.Clone(protocol.SessionCapabilities), protocol.CapabilityRoomsWaiting)
	m.waiting.list = rooms
	return m
}

func plainLines(lines []string) string { return ansi.Strip(strings.Join(lines, "\n")) }

func TestTheCardOfWhatWaits(t *testing.T) {
	added := protocol.RoomWaiting{Contact: homeKey, Room: "studio", AddedAt: at(0), Gen: 1, Pairing: 3}
	for name, c := range map[string]struct {
		rooms []protocol.RoomWaiting
		want  []string
	}{
		"nothing":      {nil, nil},
		"one tag":      {[]protocol.RoomWaiting{tagsIn("launch", 1, "claude-1")}, []string{"┌ # launch waits for you", "│ claude-1 tagged you at 13:40", "└ Ctrl+G launch"}},
		"more tags":    {[]protocol.RoomWaiting{tagsIn("launch", 3, "claude-1", "codex")}, []string{"│ claude-1 and codex tagged you in 3 posts since 13:40"}},
		"added":        {[]protocol.RoomWaiting{added}, []string{"┌ New room: # studio", "│ You were added · 13:40 · on "}},
		"one and new":  {[]protocol.RoomWaiting{tagsIn("launch", 1, "codex"), added}, []string{"┌ # launch waits for you", "│ codex tagged you at 13:40", "│ New room: # studio", "└ Ctrl+G launch"}},
		"nobody known": {[]protocol.RoomWaiting{tagsIn("launch", 3)}, []string{"│ You're tagged in 3 posts since 13:40"}},
		"several": {[]protocol.RoomWaiting{tagsIn("ops", 1, "codex"), tagsIn("launch", 5, "claude-1", "codex", "worker"), tagsIn("docs", 2, "codex"), tagsIn("web", 1, "codex"), added},
			[]string{"┌ 4 rooms wait for you", "│ # launch  claude-1 and 2 others tagged you in 5 posts", "│ # docs    codex tagged you in 2 posts", "│ and 1 more · Ctrl+G shows them", "│ New room: # studio", "└ Ctrl+G and the room's name"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := plainLines(waitingFor(c.rooms...).waitingCard(allKey))
			for _, line := range c.want {
				if !strings.Contains(got, line) {
					t.Errorf("no %q in\n%s", line, got)
				}
			}
			if c.want == nil && got != "" {
				t.Errorf("shows\n%s", got)
			}
		})
	}
}

// The room in front of you is never told as waiting elsewhere, in the card
// or the footer.
func TestTheOpenRoomDoesNotWaitElsewhere(t *testing.T) {
	m := waitingFor(tagsIn("studio", 2, "codex"))
	if card := m.waitingCard(roomKey("studio")); card != nil {
		t.Errorf("shows %s", plainLines(card))
	}
	if got := ansi.Strip(m.waitingReminder()); got != "!2 wait in # studio · Ctrl+G go to" {
		t.Errorf("elsewhere the footer says %q", got)
	}
	m.selectView(roomKey("studio"))
	if got := m.waitingReminder(); got != "" {
		t.Errorf("in the room the footer says %q", ansi.Strip(got))
	}
}

// openedAtTag is the model in room studio, whose newest tag is loaded.
func openedAtTag(loaded bool) *Model {
	r := tagsIn("studio", 1, "codex")
	r.ThroughID = "tag"
	m := waitingFor(r)
	if loaded {
		m.timeline.entries["tag"] = &entry{}
	}
	m.selectView(roomKey("studio"))
	return m
}

func TestARoomIsNotSeenBeforeItsTagIsInView(t *testing.T) {
	if _, ok := waitingFor(tagsIn("studio", 1, "codex")).seenNow(); ok {
		t.Error("reported before it was opened")
	}
	if msg, ok := openedAtTag(false).seenNow(); ok {
		t.Errorf("reported before the post was loaded: %+v", msg)
	}
}

func TestAnOpenedRoomSaysWhatWasSeen(t *testing.T) {
	msg, ok := openedAtTag(true).seenNow()
	if !ok {
		t.Fatal("not reported")
	}
	got := []any{msg.RoomOp, msg.Room, msg.Seq}
	if want := []any{protocol.RoomOpSeen, "studio", uint64(9)}; !slices.Equal(got, want) {
		t.Fatalf("reports %v, want %v", got, want)
	}
}

func TestWhatTheBrokerTookIsReportedOnce(t *testing.T) {
	m := openedAtTag(true)
	m.seenNow()
	m.waitingResult(pendingRequest{}, protocol.Message{RoomsWaiting: &protocol.RoomsWaiting{Rooms: m.waiting.list}})
	if _, again := m.seenNow(); again {
		t.Error("reported twice")
	}
	m.waiting.list[0].Through = 12
	if _, later := m.seenNow(); !later {
		t.Error("a later tag isn't reported")
	}
}

func TestARoomYouWereAddedToIsNewInTheList(t *testing.T) {
	m := waitingFor(protocol.RoomWaiting{Contact: homeKey, Room: "studio", AddedAt: at(0), Gen: 1, Pairing: 3})
	m.refreshDirectory()
	i := slices.IndexFunc(m.navItems(), func(it navItem) bool { return it.key.isHosted() && it.key.room == "studio" })
	if i < 0 || !m.navItems()[i].added {
		t.Fatal("the room isn't marked")
	}
	if got := m.sideRight(m.navItems()[i]).text; got != "new" {
		t.Fatalf("the list says %q", got)
	}
}

// A room's tags are marked in the list also while its posts aren't loaded.
func TestTagsNotLoadedAreMarkedInTheList(t *testing.T) {
	m := waitingFor(tagsIn("studio", 3, "codex"))
	m.refreshDirectory()
	i := slices.IndexFunc(m.navItems(), func(it navItem) bool { return it.key == roomKey("studio") })
	if i < 0 || m.sideRight(m.navItems()[i]).text != "!3" {
		t.Fatalf("no !3 in the list: %+v", m.navItems())
	}
}

// A broker that doesn't answer this is never asked; a read that failed is
// made again on the next event, and what was shown stays.
func TestWhatWaitsIsAskedOnlyWhereItIsAnswered(t *testing.T) {
	m := waitingFor(tagsIn("launch", 1, "codex"))
	m.waiting.stale = true
	answers := m.session.Capabilities
	m.session.Capabilities = protocol.SessionCapabilities
	if m.waitingFollowUp(); m.waiting.inFlight {
		t.Fatal("an older broker was asked")
	}
	m.session.Capabilities = answers
	if m.waitingFollowUp(); !m.waiting.inFlight {
		t.Fatal("not asked")
	}
	m.waitingResult(pendingRequest{}, protocol.Message{Type: protocol.TypeError, Code: protocol.ErrInternal})
	if len(m.waiting.list) != 1 {
		t.Fatal("a failed read cleared what waits")
	}
	m.applyEvent(&protocol.SessionEvent{Kind: protocol.EventStageChanged})
	if m.waitingFollowUp(); !m.waiting.inFlight {
		t.Fatal("not asked again")
	}
}

func TestADayAgoSaysTheDay(t *testing.T) {
	if got := clockOrDay(*at(2)); got != at(2).Format("Mon 15:04") {
		t.Errorf("two days ago is %q", got)
	}
	if got := clockOrDay(*at(20)); got != at(20).Format("2 Jan 15:04") {
		t.Errorf("twenty days ago is %q", got)
	}
}
