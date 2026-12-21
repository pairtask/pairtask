package desktop

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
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
	conv := inboxConversation(t, f, InboxArgs{})
	desktopSpaceCheck(t, strings.HasPrefix(conv.Warning, "Inbox full: 256 messages from Inbox Contact"), "warning: %q", conv.Warning)
	desktopSpaceCheck(t, conv.Inbox != nil && conv.Inbox.Waiting == 256 && conv.Inbox.Limit == 256, "inbox load: %+v", conv.Inbox)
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
	_, err := s.Share(ctx, f.contact, []string{DesktopApp}, time.Now())
	incrementalOK(t, err)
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

// newestCursor is the cursor of the newest message with the contact: what
// a client that was shown everything passes as upto.
func newestCursor(t *testing.T, f *incrementalFixture) int64 {
	t.Helper()
	page, err := f.node.contactPage(context.Background(), f.contact, 0)
	incrementalOK(t, err)
	var newest int64
	for _, m := range page.Messages {
		newest = max(newest, m.Cursor)
	}
	return newest
}

// unreadIDs are the received messages with the contact still unread, by ID.
func unreadIDs(t *testing.T, f *incrementalFixture) map[string]bool {
	t.Helper()
	rows, _, err := f.node.own.st.PeerMessages().Page(context.Background(), f.contact, 0, 1000)
	incrementalOK(t, err)
	ids := map[string]bool{}
	for _, r := range rows {
		if r.Direction == messaging.DirIn && r.ReadAt == nil {
			ids[r.ID] = true
		}
	}
	return ids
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

	upto := newestCursor(t, f)
	for _, bad := range []ReadArgs{{From: f.contact, All: true, Upto: upto, IDs: []string{"in-1"}}, {From: f.contact, All: true}, {From: f.contact, Upto: upto, IDs: []string{"in-1"}}} {
		_, err = f.node.markReadTool(ctx, bad)
		desktopSpaceCheck(t, err != nil, "taken: %+v", bad)
	}
	out, err := f.node.markReadTool(ctx, ReadArgs{From: f.contact, All: true, Upto: upto})
	incrementalOK(t, err)
	desktopSpaceCheck(t, out.Marked == messaging.UnreadMessages && out.Remaining == 0 && !out.RemainingUnknown, "marked: %+v", out)
	again, err := f.node.markReadTool(ctx, ReadArgs{From: f.contact, All: true, Upto: upto})
	incrementalOK(t, err)
	desktopSpaceCheck(t, again.Marked == 0, "marked again: %+v", again)

	room, err := s.Accept(ctx, f.contact, messaging.Message{ID: "held", N: 257, CreatedAt: f.at, Text: "incoming"}, f.at)
	incrementalOK(t, err)
	desktopSpaceCheck(t, room.Stored, "no room after marking all read: %+v", room)
}

// A message that arrives after the person looked, before the tool reads
// its first page, isn't marked read: upto bounds page one too.
func TestMarkReadAllLeavesWhatArrivedAfterThePersonLooked(t *testing.T) {
	f := newIncrementalFixture(t)
	for i := 1; i <= 70; i++ {
		f.incoming(t, i)
	}
	upto := newestCursor(t, f) // what the person was shown
	f.incoming(t, 71)          // arrives before the click is handled
	out, err := f.node.markReadTool(context.Background(), ReadArgs{From: f.contact, All: true, Upto: upto})
	incrementalOK(t, err)
	desktopSpaceCheck(t, out.Marked == 70 && out.Remaining == 1, "marked: %+v", out)
	left := unreadIDs(t, f)
	desktopSpaceCheck(t, len(left) == 1 && left["in-71"], "still unread: %v", left)
}

// An unread message under pages of read ones is reached: the walk goes to
// the oldest page, and isn't stopped by a page with nothing unread on it.
func TestMarkReadAllReachesAnOldUnreadMessage(t *testing.T) {
	f := newIncrementalFixture(t)
	ctx := context.Background()
	s := f.node.own.st.PeerMessages()
	f.incoming(t, 1) // stays unread, and ends up three pages down
	var read []string
	for i := 2; i <= 200; i++ {
		f.incoming(t, i)
		read = append(read, fmt.Sprintf("in-%d", i))
	}
	for chunk := range slices.Chunk(read, 64) {
		_, err := s.MarkRead(ctx, f.contact, chunk, f.at)
		incrementalOK(t, err)
	}
	out, err := f.node.markReadTool(ctx, ReadArgs{From: f.contact, All: true, Upto: newestCursor(t, f)})
	incrementalOK(t, err)
	desktopSpaceCheck(t, out.Marked == 1 && out.Remaining == 0, "marked: %+v", out)
	desktopSpaceCheck(t, len(unreadIDs(t, f)) == 0, "the old message is still unread")
}

// Messages from an earlier pairing are listed, and counted unread, with the
// current pairing's: mark_read with all marks them too, each in its own
// pairing, so the count it leaves is the one the person can act on.
func TestMarkReadAllMarksAnEarlierPairingsMessages(t *testing.T) {
	f := newIncrementalFixture(t)
	ctx := context.Background()
	for i := 1; i <= 3; i++ {
		f.incoming(t, i)
	}
	pairAgain(t, f)
	for i := 4; i <= 5; i++ {
		f.incoming(t, i)
	}
	out, err := f.node.markReadTool(ctx, ReadArgs{From: f.contact, All: true, Upto: newestCursor(t, f)})
	incrementalOK(t, err)
	desktopSpaceCheck(t, out.Marked == 5 && out.Remaining == 0 && !out.RemainingUnknown, "marked: %+v", out)
	desktopSpaceCheck(t, len(unreadIDs(t, f)) == 0, "still unread: %v", unreadIDs(t, f))
}

// pairAgain ends the fixture's pairing and pairs with the same workspace
// again: a second pairing, whose messages are told apart from the first's.
func pairAgain(t *testing.T, f *incrementalFixture) {
	t.Helper()
	ctx, st := context.Background(), f.node.own.st
	audit, err := st.RecordOperatorAudit(ctx, store.OperatorAudit{Action: "contact unpair", MessageID: "again-unpair", Scope: f.contact, Result: store.AuditPending})
	incrementalOK(t, err)
	_, _, err = st.UnpairContact(ctx, store.ContactUnpair{OperationID: "again-unpair", Contact: f.contact, Confirm: f.contact, SeenEpoch: 1, AuditID: audit, At: f.at})
	incrementalOK(t, err)
	mark, err := st.PairingMark(ctx)
	incrementalOK(t, err)
	o := peer.PairingOutcome{OperationID: "again-install", InvitationID: "again-invitation", IdentityKey: f.contact, Name: "Inbox Contact",
		TranscriptID: make([]byte, 64), At: f.at, Mode: peer.ModeEpoch, BegunMark: mark}
	_, err = st.Commit(ctx, o)
	incrementalOK(t, err)
	_, err = st.Accept(ctx, f.contact)
	incrementalOK(t, err)
	_, err = st.DeliverExchange(ctx, peer.ExchangeDelivery{IdentityKey: f.contact, OperationID: o.OperationID, Decision: peer.PairingAccepted, At: f.at})
	incrementalOK(t, err)
}
