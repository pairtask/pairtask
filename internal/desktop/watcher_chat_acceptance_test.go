package desktop_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/bridge"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/desktop"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Production supplies a notifier even when another copy of Desktop displays
// notifications. Its background watcher must leave the inbox for the user.
func TestDesktopWatcherLeavesChatOwnershipToThePerson(t *testing.T) {
	dir := shortDir(t)
	enabled := true
	cfg := desktop.Config{Dir: dir, Name: "mac", NotifyGiven: &enabled, Notify: func(context.Context, string, string) error { return nil }}
	n, err := desktop.Start(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	agent := macAgent(t, dir, "app")
	eventually(t, "the operator door opens", doorListens(desktop.OperatorSocketPath(dir)))
	dial := chat.SocketDialer(desktop.OperatorSocketPath(dir), 5*time.Second)
	first, owner, err := dial(t.Context())
	if err != nil {
		t.Fatalf("first terminal with notifications enabled: %v", err)
	}
	defer first.Close()
	if _, err := first.Request(protocol.Message{Type: protocol.TypeOperatorSnapshot}); err != nil {
		t.Fatal(err)
	}
	nextEvent(t, first, protocol.TypeOperatorSnapshot)
	other, _, err := dial(t.Context())
	if err == nil {
		other.Close()
		t.Fatal("two independent terminals both took the inbox")
	}
	var busy *chat.OwnerBusyError
	if !errors.As(err, &busy) || busy.Owner.SessionID != owner.SessionID {
		t.Fatalf("other terminal must report first owner, got %v", err)
	}
	id := send(t, agent, bridge.SendRequest{To: "operator", Text: "live with notifications"})
	nextEvent(t, first, protocol.TypeEvent)
	checkChatHistoryOnce(t, first, id)
}

func checkChatHistoryOnce(t *testing.T, first chat.Transport, id string) {
	t.Helper()
	if _, err := first.Request(protocol.Message{Type: protocol.TypeOperatorHistory, PageRequest: &protocol.PageRequest{Limit: 20}}); err != nil {
		t.Fatal(err)
	}
	history := nextEvent(t, first, protocol.TypeOperatorHistory).History
	found := 0
	for _, entry := range history.Entries {
		if entry.Message.MessageID == id {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("expected one copy in history, found %d", found)
	}
}
