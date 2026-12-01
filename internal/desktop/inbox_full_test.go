package desktop

import (
	"context"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// A full inbox is never silent to a polling client (#511): check_inbox
// warns before this inbox is full, and says when this node's own messages
// wait because theirs is.

// inboxConversation is check_inbox's one conversation with the contact.
func inboxConversation(t *testing.T, f *incrementalFixture, args InboxArgs) Conversation {
	t.Helper()
	args.From, args.Consumer = f.contact, "reader"
	convs, err := f.node.inbox(context.Background(), args)
	incrementalOK(t, err)
	desktopSpaceCheck(t, len(convs) == 1, "conversations: %+v", convs)
	return convs[0]
}

func TestCheckInboxWarnsBeforeTheInboxIsFull(t *testing.T) {
	f := newIncrementalFixture(t)
	for i := 1; i < protocol.InboxWarnAt; i++ {
		f.incoming(t, i)
	}
	desktopSpaceCheck(t, inboxConversation(t, f, InboxArgs{NewOnly: true}).Warning == "", "warned below the mark")
	f.incoming(t, protocol.InboxWarnAt)
	// A poll that marks nothing read still carries the warning, every time.
	for range 2 {
		warning := inboxConversation(t, f, InboxArgs{NewOnly: true}).Warning
		desktopSpaceCheck(t, strings.HasPrefix(warning, "200 messages from Inbox Contact aren't marked read. At 256"), "warning: %q", warning)
	}
	for i := protocol.InboxWarnAt + 1; i <= messaging.UnreadMessages; i++ {
		f.incoming(t, i)
	}
	full := inboxConversation(t, f, InboxArgs{}).Warning
	desktopSpaceCheck(t, strings.HasPrefix(full, "Inbox full: 256 messages from Inbox Contact"), "warning: %q", full)
}

func TestCheckInboxAndSendSayWhenTheirInboxHoldsOurMessages(t *testing.T) {
	f := newIncrementalFixture(t)
	f.outgoing(t, 1)
	s, ctx := f.node.own.st.PeerMessages(), context.Background()
	desktopSpaceCheck(t, inboxConversation(t, f, InboxArgs{}).Held == nil, "held before any refusal")
	incrementalOK(t, s.Refused(ctx, f.contact, messaging.Refused{ID: "out-1", Refusal: messaging.Refuse(messaging.ReasonInboxFull)}))
	held := inboxConversation(t, f, InboxArgs{}).Held
	desktopSpaceCheck(t, held != nil && held.Reason == protocol.HeldInboxFull && held.Queued == 1, "held: %+v", held)

	// The next message is told it waits behind the held one.
	message, err := f.node.send(ctx, SendArgs{To: f.contact, Text: "another"})
	incrementalOK(t, err)
	sent := SendResult{Message: message, Held: f.node.heldBy(ctx, message.Contact)}
	desktopSpaceCheck(t, sent.Held != nil && sent.Held.Queued == 1, "send result: %+v", sent)
}
