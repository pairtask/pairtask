package store_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// An agent hears of it when a paired workspace refuses its message for good
// (#748): before, a send said "written" and only request_status, asked
// again, said that nothing arrived.

func refusedSend(t *testing.T, f workspaceStoreFixture, w store.WorkspaceSend) {
	t.Helper()
	seq, err := f.db.LastSeq(context.Background())
	pairOK(t, err)
	w.Msg.Seq = seq + 1
	_, err = f.db.QueueWorkspaceSend(context.Background(), w)
	pairOK(t, err)
}

func refusedPost(f workspaceStoreFixture, id, room string) store.WorkspaceSend {
	w := f.request(id)
	w.Msg.To, w.Msg.Room = "", room
	return w
}

func refuseMessage(t *testing.T, f workspaceStoreFixture, id, reason string) {
	t.Helper()
	pairOK(t, f.db.PeerMessages().Refused(context.Background(), f.key, messaging.Refused{ID: id, Refusal: messaging.Refuse(reason)}))
}

func onlyNotice(t *testing.T, f workspaceStoreFixture) store.RemoteImport {
	t.Helper()
	notices := refusalPending(t, f)
	if len(notices) != 1 {
		t.Fatalf("%d refusal notices, want one: %+v", len(notices), notices)
	}
	return notices[0]
}

func noticeSays(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("notice lacks %q: %s", want, text)
		}
	}
}

func TestRefusedRoomPostTellsItsSender(t *testing.T) {
	f := workspaceStore(t)
	refusedSend(t, f, refusedPost(f, "lost-post", "pairtask-dev"))
	refuseMessage(t, f, "lost-post", messaging.ReasonNotMember)
	imp := onlyNotice(t, f)
	pairEqual(t, fmt.Sprint(imp.Recipients), "[sender]")
	noticeSays(t, imp.Text, "#pairtask-dev", "did not arrive", "not_member", "/rooms pairtask-dev add @sender@WORKSPACE", "send it again")

	msg := refusalImport(t, f, imp).Msg
	pairEqual(t, msg.InReplyTo, "lost-post")
	pairEqual(t, msg.To, "sender")
	pairEqual(t, msg.Origin, protocol.OriginRemote)
	pairEqual(t, msg.Remote.Sender, messaging.SystemSender)
}

func TestRefusedDirectMessageTellsItsSender(t *testing.T) {
	f := workspaceStore(t)
	refusedSend(t, f, f.request("lost-message"))
	refuseMessage(t, f, "lost-message", messaging.ReasonNotShared)
	imp := onlyNotice(t, f)
	noticeSays(t, imp.Text, "target isn't shared", "not_shared", "send it again")
	pairEqual(t, refusalImport(t, f, imp).Msg.InReplyTo, "lost-message")
}

func TestRefusedMessageWithoutAKnownFixSaysItsReason(t *testing.T) {
	f := workspaceStore(t)
	refusedSend(t, f, f.request("too-large"))
	refuseMessage(t, f, "too-large", messaging.ReasonTooLarge)
	imp := onlyNotice(t, f)
	noticeSays(t, imp.Text, "too_large")
	if strings.Contains(imp.Text, "operator can") {
		t.Errorf("notice offers an unrelated fix: %s", imp.Text)
	}
}

// The notice is pairtask's own: it never counts as the workspace's answer.
func TestRefusalNoticeIsNotTheReply(t *testing.T) {
	f := workspaceStore(t)
	refusedSend(t, f, f.request("asked"))
	refuseMessage(t, f, "asked", messaging.ReasonNotShared)
	refusalImport(t, f, onlyNotice(t, f))
	status, err := f.db.PairedRequestStatus(context.Background(), "sender", "asked")
	pairOK(t, err)
	pairEqual(t, status.Delivery, messaging.StateRefused)
	pairEqual(t, status.ReplyID, "")
}

func TestRefusalRepeatedOrTooLateTellsNothingMore(t *testing.T) {
	f := workspaceStore(t)
	refusedSend(t, f, f.request("repeated"))
	refuseMessage(t, f, "repeated", messaging.ReasonNotShared)
	refuseMessage(t, f, "repeated", messaging.ReasonNotShared)
	refusalImport(t, f, onlyNotice(t, f))
	refuseMessage(t, f, "repeated", messaging.ReasonNotShared)

	refusedSend(t, f, f.request("delivered"))
	pairOK(t, f.db.PeerMessages().Delivered(context.Background(), f.key, "delivered", messageAt))
	refuseMessage(t, f, "delivered", messaging.ReasonNotShared)
	pairEqual(t, len(refusalPending(t, f)), 0)
}

func TestTransientRefusalTellsNothing(t *testing.T) {
	f := workspaceStore(t)
	refusedSend(t, f, f.request("waiting"))
	refuseMessage(t, f, "waiting", messaging.ReasonInboxFull)
	pairEqual(t, len(refusalPending(t, f)), 0)
}

// The follow-up of a request past its deadline is pairtask's, not the
// agent's: its refusal isn't news of a message the agent sent.
func TestRefusedDeadlineFollowUpTellsNothing(t *testing.T) {
	f := workspaceStore(t)
	due := messageAt.Add(time.Hour)
	w := f.request("asked")
	w.Msg.ExpectedBy = &due
	refusedSend(t, f, w)
	pairOK(t, f.db.PeerMessages().Delivered(context.Background(), f.key, "asked", messageAt))
	seq, err := f.db.LastSeq(context.Background())
	pairOK(t, err)
	late := due.Add(time.Minute)
	cursors, err := f.db.DueRequestDeadlines(context.Background(), late)
	pairOK(t, err)
	pairEqual(t, len(cursors), 1)
	_, err = f.db.NotifyRequestDeadline(context.Background(), cursors[0], store.DeadlineDelivery{Seq: seq + 1, Sessions: map[string]string{"sender": "session-sender"}, Now: late})
	pairOK(t, err)

	var followUp string
	pairOK(t, f.raw.QueryRow(`SELECT message_id FROM peer_messages WHERE direction = 'out' AND message_id != 'asked'`).Scan(&followUp))
	refuseMessage(t, f, followUp, messaging.ReasonNotShared)
	pairEqual(t, len(refusalPending(t, f)), 0)
}

// A post in a room here reached the room; a copy one workspace refuses is
// no failure of the agent's post.
func TestRefusedCopyOfARoomHereTellsNothing(t *testing.T) {
	r := newRoomCopyFixture(t, 1)
	r.post(t, "room-post")
	f := workspaceStoreFixture{r.db, r.raw, r.contacts[0]}
	var copyID string
	pairOK(t, r.raw.QueryRow(`SELECT message_id FROM peer_messages WHERE contact = ? AND direction = 'out'`, f.key).Scan(&copyID))
	refuseMessage(t, f, copyID, messaging.ReasonNotShared)
	pairEqual(t, r.count(t, `SELECT COUNT(*) FROM peer_messages WHERE message_id = ? AND state = 'refused'`, copyID), 1)
	pairEqual(t, len(refusalPending(t, f)), 0)
}

// Refused messages share the bound of refused review requests: past it one
// summary counts the rest, whichever they are.
func TestRefusedMessagesShareTheNoticeBound(t *testing.T) {
	f := workspaceStore(t)
	for i := 1; i < store.RefusalNoticesPerAgent; i++ {
		id := fmt.Sprintf("post-%02d", i)
		refusedSend(t, f, refusedPost(f, id, "pairtask-dev"))
		refuseMessage(t, f, id, messaging.ReasonNotMember)
	}
	refusalBatch(t, f, 1, 1)
	refusedSend(t, f, refusedPost(f, "post-last", "pairtask-dev"))
	refuseMessage(t, f, "post-last", messaging.ReasonNotMember)
	pairEqual(t, len(refusalPending(t, f)), store.RefusalNoticesPerAgent)
	noticeSays(t, refusalSummary(t, f).Text, "1 more", "messages", "request_status", "reviews_asked")
}
