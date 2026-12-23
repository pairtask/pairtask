package chat

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestChatDesignNoticeWithActionCardKeepsReadsVisible(t *testing.T) {
	m := New(Options{})
	t.Cleanup(m.cancel)
	m.termWidth, m.width, m.height, m.conn, m.baseline = 80, 80, 20, Connected, true
	m.session.Capabilities = protocol.SessionCapabilities
	key := "sha256:" + strings.Repeat("a", 64)
	m.pairing.snapshot = &protocol.PairingSnapshot{Contacts: []protocol.PairingContactView{
		{IdentityKey: key, Name: "Peer", Confirmed: true},
	}}
	m.conv.selected = contactKey(key)
	at := time.Now().Add(-time.Minute)
	topic := protocol.ContactMessageView{ID: "covered", Cursor: 1, Direction: "in", State: "received",
		From: "hidden-author", Text: "HIDDEN-READ-CANDIDATE", CreatedAt: at}
	newer := protocol.ContactMessageView{ID: "tail", Cursor: 2, Direction: "in", State: "read",
		From: "another-author", Text: strings.Repeat("newer visible message row\n", 12) + "end", CreatedAt: at.Add(time.Second)}
	thread := m.contacts.thread(key)
	thread.loaded = true
	thread.merge([]protocol.ContactMessageView{topic, newer})
	m.startCard(&actionCard{id: "share-test", kind: cardShare, conv: contactKey(key),
		contact: key, agents: []string{"builder"}, at: at.Add(2 * time.Second)})
	visibleCases := 0
	for height := 14; height <= 35; height++ {
		m.height = height
		m.status = ""
		if !strings.Contains(ansi.Strip(m.View().Content), topic.Text) {
			continue
		}
		visibleCases++
		m.status = strings.Repeat("the action could not finish in time ", 12)
		screen := ansi.Strip(m.View().Content)
		visible := strings.Contains(screen, topic.Text) || strings.Contains(screen, topic.From)
		if !visible && slices.Contains(m.shownUnread(key), topic.ID) {
			t.Errorf("%d rows: a notice hid every line of the message, but it would still be marked read", height)
		}
	}
	if visibleCases == 0 {
		t.Fatal("fixture never showed the message before its notice")
	}
}
