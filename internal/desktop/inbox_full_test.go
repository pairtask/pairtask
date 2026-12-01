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

// quickReads lets a test's reads return at once: its fixture's contact has
// no address, so no session can finish, and nothing here is about waiting.
func quickReads(t *testing.T) {
	t.Helper()
	was := syncBudget
	syncBudget = 0
	t.Cleanup(func() { syncBudget = was })
}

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
	quickReads(t)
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
	quickReads(t)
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

// polled is a new_only poll's conversations with the contact: none when
// the poll has nothing to say.
func polled(t *testing.T, f *incrementalFixture) []Conversation {
	t.Helper()
	convs, err := f.node.inbox(context.Background(), InboxArgs{From: f.contact, Consumer: "reader", NewOnly: true, Limit: 50})
	incrementalOK(t, err)
	return convs
}

// A consumer that has been shown every message, and marks none read, is
// still warned on each poll: the poll returns the conversation with its
// warning and no messages.
func TestAPollWithNothingNewStillWarns(t *testing.T) {
	quickReads(t)
	f := newIncrementalFixture(t)
	for i := 1; i <= protocol.InboxWarnAt; i++ {
		f.incoming(t, i)
	}
	for shown := 0; shown < protocol.InboxWarnAt; {
		convs := polled(t, f)
		desktopSpaceCheck(t, len(convs) == 1 && len(convs[0].Messages) > 0, "poll stopped at %d shown: %+v", shown, convs)
		shown += len(convs[0].Messages)
	}
	for range 2 {
		convs := polled(t, f)
		desktopSpaceCheck(t, len(convs) == 1, "an exhausted poll dropped the warning: %+v", convs)
		desktopSpaceCheck(t, len(convs[0].Messages) == 0 && strings.HasPrefix(convs[0].Warning, "200 messages from Inbox Contact"), "poll: %+v", convs[0])
	}
}

// A node that only sent, and received nothing, is told on a new_only poll
// that their inbox holds its messages; without a hold the poll is empty.
func TestAPollWithNothingNewStillSaysWhatIsHeld(t *testing.T) {
	quickReads(t)
	f := newIncrementalFixture(t)
	f.outgoing(t, 1)
	polled(t, f) // the fixture's contact has no address: that sync failure is said once
	desktopSpaceCheck(t, len(polled(t, f)) == 0, "a quiet poll returned a conversation")
	incrementalOK(t, f.node.own.st.PeerMessages().Refused(context.Background(), f.contact,
		messaging.Refused{ID: "out-1", Refusal: messaging.Refuse(messaging.ReasonInboxFull)}))
	for range 2 {
		convs := polled(t, f)
		desktopSpaceCheck(t, len(convs) == 1 && convs[0].Held != nil && convs[0].Held.Queued == 1 && len(convs[0].Messages) == 0, "poll: %+v", convs)
	}
}

// mark_read with all clears a full inbox in one call (#511), across the
// pages of its history, and their held messages then have room.
func TestMarkReadAllClearsAFullInbox(t *testing.T) {
	f := newIncrementalFixture(t)
	for i := 1; i <= messaging.UnreadMessages; i++ {
		f.incoming(t, i)
	}
	ctx := context.Background()
	s := f.node.own.st.PeerMessages()
	full, err := s.Accept(ctx, f.contact, messaging.Message{ID: "held", N: 257, CreatedAt: f.at, Text: "incoming"}, f.at)
	incrementalOK(t, err)
	desktopSpaceCheck(t, full.Refusal.Reason == messaging.ReasonInboxFull, "the 257th message: %+v", full)

	_, err = f.node.markReadTool(ctx, ReadArgs{From: f.contact, All: true, IDs: []string{"in-1"}})
	desktopSpaceCheck(t, err != nil, "ids and all together were taken")
	out, err := f.node.markReadTool(ctx, ReadArgs{From: f.contact, All: true})
	incrementalOK(t, err)
	desktopSpaceCheck(t, out.Marked == messaging.UnreadMessages && out.Remaining == 0, "marked: %+v", out)
	again, err := f.node.markReadTool(ctx, ReadArgs{From: f.contact, All: true})
	incrementalOK(t, err)
	desktopSpaceCheck(t, again.Marked == 0, "marked again: %+v", again)

	room, err := s.Accept(ctx, f.contact, messaging.Message{ID: "held", N: 257, CreatedAt: f.at, Text: "incoming"}, f.at)
	incrementalOK(t, err)
	desktopSpaceCheck(t, room.Stored, "no room after marking all read: %+v", room)
}
