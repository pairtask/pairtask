package chat

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestChatDesignGoToArrowKeepsHighlightOnScreen(t *testing.T) {
	m := goToVisibilityFixture(t)
	for i := 1; i <= 38; i++ {
		m.pairing.snapshot.Contacts = append(m.pairing.snapshot.Contacts, protocol.PairingContactView{
			IdentityKey: fmt.Sprintf("sha256:%064x", i),
			Name:        fmt.Sprintf("test-machine-%02d", i),
			Confirmed:   true, State: "connected",
		})
	}
	m.openGoTo()
	for range 24 {
		m.goToKey(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	items := m.goToMatches()
	if len(items) != 39 || m.goTo.sel <= m.height {
		t.Fatalf("fixture has %d places, highlight %d, height %d", len(items), m.goTo.sel, m.height)
	}
	want := rowName(items[m.goTo.sel])
	if frame := ansi.Strip(m.View().Content); !strings.Contains(frame, want) {
		t.Fatalf("highlight moved off screen to %q", want)
	}
}

func TestChatDesignNarrowGoToDoesNotReadCoveredLocalMessage(t *testing.T) {
	m := goToVisibilityFixture(t)
	e := localNoticeFixtureEntry("covered", "builder", "COVERED-LOCAL-BODY", 1, time.Now())
	e.unread = true
	m.timeline.upsert(e)
	m.openGoTo()
	frame := ansi.Strip(m.View().Content)
	if strings.Contains(frame, "COVERED-LOCAL-BODY") || !strings.Contains(frame, "Go to") {
		t.Fatal("fixture did not cover the message with the narrow picker")
	}
	if !e.unread {
		t.Fatal("the message covered by Go to was cleared from unread")
	}
}

func TestChatDesignNarrowGoToDoesNotMarkCoveredContactRead(t *testing.T) {
	m := goToVisibilityFixture(t)
	key := "sha256:" + strings.Repeat("a", 64)
	m.conv.selected = contactKey(key)
	m.pairing.snapshot.Contacts = []protocol.PairingContactView{{IdentityKey: key, Name: "Peer", Confirmed: true}}
	thread := m.contacts.thread(key)
	thread.loaded = true
	thread.merge([]protocol.ContactMessageView{{ID: "covered-peer", Cursor: 1, Direction: "in", State: "received",
		From: "peer", Text: "COVERED-CONTACT-BODY", CreatedAt: time.Now()}})
	m.openGoTo()
	frame := ansi.Strip(m.View().Content)
	if strings.Contains(frame, "COVERED-CONTACT-BODY") || !strings.Contains(frame, "Go to") {
		t.Fatal("fixture did not cover the machine message with the narrow picker")
	}
	if ids := m.shownUnread(key); len(ids) != 0 {
		t.Fatalf("the picker hid a message that would still be marked read: %v", ids)
	}
}

func goToVisibilityFixture(t *testing.T) *Model {
	t.Helper()
	m := New(Options{})
	t.Cleanup(m.cancel)
	m.termWidth, m.width, m.height, m.conn, m.baseline = 80, 80, 18, Connected, true
	m.session.Capabilities = protocol.SessionCapabilities
	m.pairing.snapshot = &protocol.PairingSnapshot{}
	m.view.following = true
	return m
}
