package desktop

import (
	"context"
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// A message to an agent alone stays in history, but the operator cannot
// mark it read. A message to both still belongs in the operator's count.
func TestOperatorUnreadMatchesMarkAllAcrossRoutedHistory(t *testing.T) {
	quickReads(t)
	f := newIncrementalFixture(t)
	ctx := context.Background()
	f.incoming(t, 1)
	f.incomingToAgent(t, messaging.Message{ID: "old-agent", N: 2})
	pairAgain(t, f)
	f.incomingToAgent(t, messaging.Message{ID: "current-agent", N: 3})
	f.incomingToAgent(t, messaging.Message{ID: "both", N: 4, Operator: true})
	conv := inboxConversation(t, f, InboxArgs{})
	desktopSpaceCheck(t, conv.Unread == 2 && !conv.UnreadIncomplete, "operator unread: %d", conv.Unread)
	pm := f.node.own.st.PeerMessages()
	current, err := pm.UnreadCount(ctx, f.contact, false)
	incrementalOK(t, err)
	desktopSpaceCheck(t, current == 1, "current pairing unread: %d", current)
	result, err := f.node.markReadTool(ctx, ReadArgs{From: f.contact, All: true, Upto: conv.Next})
	incrementalOK(t, err)
	desktopSpaceCheck(t, result == (ReadResult{Marked: 2}), "mark all: %+v", result)
	after := inboxConversation(t, f, InboxArgs{})
	desktopSpaceCheck(t, after.Unread == 0 && !after.UnreadIncomplete, "still unread: %d", after.Unread)
	routed := 0
	for _, m := range after.Messages {
		if m.State == messaging.StateRouted && m.ReadAt == nil {
			routed++
		}
	}
	desktopSpaceCheck(t, routed == 2, "agent-only rows kept without a human read: %d", routed)
}

func (f *incrementalFixture) incomingToAgent(t *testing.T, msg messaging.Message) {
	t.Helper()
	ctx, db := context.Background(), f.node.own.st
	_, err := db.ClaimPendingFor(ctx, protocol.Recipient{AgentID: "target", SessionID: "fixture"}, 12)
	incrementalOK(t, err)
	pm := db.PeerMessages()
	_, err = pm.Share(ctx, f.contact, []string{"target"}, f.at)
	incrementalOK(t, err)
	msg.CreatedAt = f.at
	msg.Text = "test"
	msg.From = "author"
	msg.To = []string{"target"}
	result, err := pm.Accept(ctx, f.contact, msg, f.at)
	incrementalOK(t, err)
	desktopSpaceCheck(t, result.Stored, "incoming %s: %+v", msg.ID, result)
}

// A broker without an unread total leaves the window to count the rows.
func TestOperatorUnreadFallbackExcludesOnlyAgentDeliveries(t *testing.T) {
	rows := []protocol.ContactMessageView{
		{ID: "agent", Direction: "in", State: "routed"},
		{ID: "acknowledged", Direction: "in", State: "routed", LocalAcks: []string{"target"}},
		{ID: "human", Direction: "in", State: "received"},
		{ID: "notice", Direction: "in", State: "refused"},
		{ID: "legacy", Direction: "in"},
		{ID: "sent", Direction: "out"},
	}
	got, complete := unreadFromPage(&protocol.ContactMessagePage{Messages: rows}, nil)
	if got != 3 || !complete {
		t.Errorf("unread count = %d, complete = %v", got, complete)
	}
	groups := unreadReceived(rows)
	if len(groups) != 1 || !slices.Equal(groups[0].ids, []string{"human", "notice", "legacy"}) {
		t.Errorf("mark targets: %+v", groups)
	}
}
