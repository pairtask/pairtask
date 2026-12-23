package chat

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestChatDesignNoticeDoesNotClearUnreadAtLocalBlankRowThreshold(t *testing.T) {
	m := New(Options{})
	t.Cleanup(m.cancel)
	m.termWidth, m.width, m.height, m.conn, m.baseline = 80, 80, 19, Connected, true
	m.session.Capabilities = protocol.SessionCapabilities
	m.view.following = true
	at := time.Now().Add(-time.Minute)
	old := localNoticeFixtureEntry("unread-local", "first", "HIDDEN-LOCAL-CANDIDATE", 1, at)
	newer := localNoticeFixtureEntry("newer-local", "recent", strings.Repeat("newer visible message row\n", 6)+"end", 2, at.Add(time.Second))
	m.timeline.upsert(old)
	m.timeline.upsert(newer)
	if !localNoticeShows(m, old.msg.MessageID) {
		t.Fatal("fixture did not show the local message before the notice")
	}
	old.unread = true
	m.status = strings.Repeat("the action could not finish in time ", 12)
	m.View()
	if !localNoticeShows(m, old.msg.MessageID) && !old.unread {
		t.Fatal("the fully hidden local message was cleared from unread")
	}
}

func localNoticeShows(m *Model, id string) bool {
	return slices.ContainsFunc(m.mainArea(m.layout()), func(line renderLine) bool { return line.id == id })
}

func localNoticeFixtureEntry(id, from, text string, seq uint64, at time.Time) *entry {
	payload, _ := json.Marshal(map[string]string{"text": text})
	return newEntry(protocol.Message{Type: protocol.TypeMsg, MessageID: id, Seq: seq, From: from,
		To: protocol.OperatorID, Payload: payload, TS: &at, Origin: protocol.OriginAgent, Durable: true}, "received", false)
}
