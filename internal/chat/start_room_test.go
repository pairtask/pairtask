package chat

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// startedAt is hostedModel started at s, its rooms and machines not read.
func startedAt(s StartRoom) *Model {
	m := hostedModel()
	m.opts.Start = s
	return m
}

func TestTheChatOpensAtTheRoomItWasStartedAt(t *testing.T) {
	m := startedAt(StartRoom{Room: "studio"})
	m.openStart(false)
	if m.conv.selected != roomKey("studio") {
		t.Fatalf("opened %+v, status %q", m.conv.selected, m.status)
	}
}

func TestARoomElsewhereOpensOnceItsMachineIsKnown(t *testing.T) {
	m := startedAt(StartRoom{Contact: homeKey, Room: "studio"})
	before := m.conv.selected
	m.openStart(false)
	if m.conv.selected != before || m.startOpened {
		t.Fatal("opened before the machines were read")
	}
	m.openStart(true)
	if m.conv.selected != m.hostedTab(homeKey, "studio") {
		t.Fatalf("opened %+v, status %q", m.conv.selected, m.status)
	}
}

// Only once: what the person opens afterwards stays open.
func TestTheStartRoomIsOpenedOnce(t *testing.T) {
	m := startedAt(StartRoom{Room: "studio"})
	m.openStart(true)
	m.selectView(contactKey(homeKey))
	m.openStart(true)
	if m.conv.selected != contactKey(homeKey) {
		t.Fatalf("taken back to %+v", m.conv.selected)
	}
}

// A room that is gone is said, never made anew.
func TestARoomThatIsGoneIsSaidAndNotMade(t *testing.T) {
	for _, s := range []StartRoom{{Room: "gone"}, {Contact: homeKey, Room: "gone"}} {
		m := startedAt(s)
		before := m.conv.selected
		m.openStart(true)
		if m.conv.selected != before || len(m.pending) != 0 {
			t.Errorf("%+v: at %+v, %d requests", s, m.conv.selected, len(m.pending))
		}
		if !strings.Contains(m.status, "#gone") {
			t.Errorf("%+v: status %q", s, m.status)
		}
	}
}

func TestAStartRoomIsCheckedAsData(t *testing.T) {
	for _, s := range []StartRoom{{Room: "a b"}, {Room: "$(id)"}, {Room: protocol.RoomSquare}, {Contact: homeKey}, {Contact: "home", Room: "studio"}} {
		if s.Check() == nil {
			t.Errorf("%+v is accepted", s)
		}
	}
	if err := (StartRoom{}).Check(); err != nil {
		t.Errorf("no room: %v", err)
	}
}
