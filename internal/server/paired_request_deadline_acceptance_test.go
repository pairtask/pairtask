//go:build linux

package server

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

func TestPairedRequestDeadlineNudgesBothInboxes(t *testing.T) {
	f := pairedClaimSetup(t)
	const request = "question-with-deadline"
	due := time.Now().UTC().Add(time.Second).Truncate(time.Millisecond)
	msg := roomMessage(request, "worker")
	msg["workspace"], msg["expected_by"] = f.sender.key, due.Format(time.RFC3339Nano)
	operatorEqual(t, "request accepted", roomSend(f.asker, msg).text("stage"), "accepted")
	original := f.worker.read()
	requireWorkspaceAgent(t, original, f.receiver.key, "asker")
	status, _ := f.asker.request(protocol.TypeRequestStatusGet, map[string]any{"message_id": request})
	fields := sessionDecode[sessionWire](t, status, "request_status")
	operatorEqual(t, "deadline persisted", fields.text("expected_by"), due.Format(time.RFC3339Nano))
	var nudge protocol.Message
	for _, p := range []*sessionProbe{f.asker, f.worker} {
		nudge = p.read()
		operatorEqual(t, "durable nudge", nudge.Durable, true)
		if !strings.Contains(string(nudge.Payload), request) {
			t.Fatalf("nudge lacks request ID: %s", nudge.Payload)
		}
	}
	status, _ = f.asker.request(protocol.TypeRequestStatusGet, map[string]any{"message_id": request})
	fields = sessionDecode[sessionWire](t, status, "request_status")
	operatorEqual(t, "reminder does not answer request", fields.text("reply_id"), "")
	answer := roomMessage("answered-reminder", "asker")
	answer["workspace"], answer["in_reply_to"] = f.receiver.key, nudge.MessageID
	operatorEqual(t, "answer via reminder accepted", roomSend(f.worker, answer).text("stage"), "accepted")
	operatorEqual(t, "answer via reminder threads under original request", f.asker.read().InReplyTo, request)
}

func TestAnsweredRequestDeadlineStaysQuiet(t *testing.T) {
	f := pairedClaimSetup(t)
	const request = "answered-before-deadline"
	due := time.Now().UTC().Add(time.Hour)
	msg := roomMessage(request, "worker")
	msg["workspace"], msg["expected_by"] = f.sender.key, due.Format(time.RFC3339Nano)
	operatorEqual(t, "accepted", roomSend(f.asker, msg).text("stage"), "accepted")
	original := f.worker.read()
	retry := roomSend(f.asker, msg)
	operatorEqual(t, "identical retry", sessionDecode[bool](t, retry, "repeated"), true)
	msg["expected_by"] = due.Add(time.Hour).Format(time.RFC3339Nano)
	operatorEqual(t, "cannot move deadline on retry", roomSend(f.asker, msg).text("type"), protocol.TypeError)
	answer := roomMessage("on-time-answer", "asker")
	answer["in_reply_to"], answer["workspace"] = original.MessageID, f.receiver.key
	operatorEqual(t, "answer accepted", roomSend(f.worker, answer).text("stage"), "accepted")
	operatorEqual(t, "answer correlated", f.asker.read().InReplyTo, request)
	ctx := context.Background()
	later := due.Add(time.Second)
	ids, err := f.sender.f.st.DueRequestDeadlines(ctx, later)
	operatorNoError(t, err)
	operatorEqual(t, "one deadline", len(ids), 1)
	notices, err := f.sender.f.st.NotifyRequestDeadline(ctx, ids[0], store.DeadlineDelivery{Now: later})
	operatorNoError(t, err)
	operatorEqual(t, "no local reminder", notices.Local == nil, true)
	operatorEqual(t, "no peer reminder", notices.Contact, "")
	ids, err = f.sender.f.st.DueRequestDeadlines(ctx, later.Add(time.Hour))
	operatorNoError(t, err)
	operatorEqual(t, "answered deadline settled", len(ids), 0)
}

func TestFullRequesterInboxDoesNotBlockPeerReminder(t *testing.T) {
	f := pairedClaimSetup(t)
	filler, _ := roomPeer(f.sender.f.operatorFixture, "filler", protocol.Version)
	for i := 0; i < store.MaxPendingMessages; i++ {
		id := fmt.Sprintf("fill-%d", i)
		roomRecipients(t, roomSend(filler, roomMessage(id, "asker")), "asker")
		operatorEqual(t, "stalled inbox", f.asker.read().MessageID, id)
	}
	const request = "stalled-asker"
	msg := roomMessage(request, "worker")
	msg["workspace"], msg["expected_by"] = f.sender.key, time.Now().UTC().Add(time.Second).Format(time.RFC3339Nano)
	operatorEqual(t, "request accepted", roomSend(f.asker, msg).text("stage"), "accepted")
	original := f.worker.read()
	requireWorkspaceAgent(t, original, f.receiver.key, "asker")
	reminder := f.worker.read()
	if !strings.Contains(string(reminder.Payload), request) {
		t.Fatalf("peer reminder: %+v", reminder)
	}
	var ghosts int
	operatorNoError(t, f.sender.f.db.QueryRow("SELECT COUNT(*) FROM messages WHERE sender=? AND recipient='asker'", protocol.SystemSenderID).Scan(&ghosts))
	operatorEqual(t, "no partial local reminder", ghosts, 0)
	roomAcknowledge(f.asker, "fill-0")
	// Make the scheduled retry eligible without sleeping for the retry interval.
	_, err := f.sender.f.db.Exec("UPDATE paired_request_deadlines SET next_check=expected_by WHERE local_done=0")
	operatorNoError(t, err)
	operatorEqual(t, "retry rechecks the persisted schedule", roomSend(f.asker, msg).text("stage"), "accepted")
	nudge := f.asker.read()
	operatorEqual(t, "recovered inbox receives reminder", nudge.From, protocol.SystemSenderID)
}

func TestPausedRequestDeadlineDoesNotCrossPairingEpoch(t *testing.T) {
	f := pairedClaimSetup(t)
	const request = "paused-question"
	// Far enough off that the broker's own timer can't send the reminder
	// before the pause, however slow the machine.
	due := time.Now().UTC().Add(time.Hour)
	msg := roomMessage(request, "worker")
	msg["workspace"], msg["expected_by"] = f.sender.key, due.Format(time.RFC3339Nano)
	operatorEqual(t, "request accepted", roomSend(f.asker, msg).text("stage"), "accepted")
	requireWorkspaceAgent(t, f.worker.read(), f.receiver.key, "asker")
	pauseServerContact(t, f.sender.f, f.sender.key, true)
	notices := notifyOnlyDeadline(t, f.sender.f.st, due.Add(time.Second))
	operatorEqual(t, "requester is reminded while paused", notices.Local != nil, true)
	operatorEqual(t, "no reminder to a paused pairing", notices.Contact, "")
	operatorEqual(t, "remote reminder postponed", f.sender.f.count("paired_request_deadlines WHERE local_done=1 AND remote_done=0"), 1)
	_, err := f.sender.f.db.Exec("UPDATE peer_contacts SET pairing_epoch=pairing_epoch+1 WHERE identity_key=?", f.sender.key)
	operatorNoError(t, err)
	notices = notifyOnlyDeadline(t, f.sender.f.st, due.Add(time.Minute))
	operatorEqual(t, "no reminder to new pairing", notices.Contact, "")
	operatorEqual(t, "original deadline settled without a peer send", f.sender.f.count("paired_request_deadlines WHERE remote_done=1"), 1)
}

// notifyOnlyDeadline runs the one deadline due at now, as the broker's
// timer would then.
func notifyOnlyDeadline(t *testing.T, st *store.Store, now time.Time) store.DeadlineNotices {
	t.Helper()
	ctx := context.Background()
	ids, err := st.DueRequestDeadlines(ctx, now)
	operatorNoError(t, err)
	operatorEqual(t, "one due deadline", len(ids), 1)
	seq, err := st.LastSeq(ctx)
	operatorNoError(t, err)
	notices, err := st.NotifyRequestDeadline(ctx, ids[0], store.DeadlineDelivery{Seq: seq + 1, Now: now})
	operatorNoError(t, err)
	return notices
}

func TestNewRequestDeadlineMustFallWithinRetention(t *testing.T) {
	f := pairedClaimSetup(t)
	for _, due := range []time.Time{time.Now().Add(-time.Hour), time.Now().Add(31 * 24 * time.Hour)} {
		m := roomMessage("invalid-deadline", "worker")
		m["workspace"], m["expected_by"] = f.sender.key, due.UTC().Format(time.RFC3339Nano)
		r := roomSend(f.asker, m)
		operatorEqual(t, "invalid deadline rejected", r.text("code"), protocol.ErrMalformedFrame)
	}
	operatorEqual(t, "nothing scheduled", f.sender.f.count("paired_request_deadlines"), 0)
}

func TestThreadedSystemNoticeDoesNotAnswerPairedRequest(t *testing.T) {
	f := pairedClaimSetup(t)
	msg := roomMessage("status-notice", "asker")
	msg["workspace"], msg["in_reply_to"] = f.receiver.key, f.localID
	operatorEqual(t, "reply accepted", roomSend(f.worker, msg).text("stage"), "accepted")
	imported := f.asker.read()
	// A room delivery notice is threaded under the original request by the
	// importer. Its reserved sender distinguishes it from the agent's answer.
	_, err := f.sender.f.db.Exec("UPDATE message_metadata SET remote_sender=? WHERE message_id=?", protocol.SystemSenderID, imported.MessageID)
	operatorNoError(t, err)
	status, err := f.sender.f.st.PairedRequestStatus(context.Background(), "asker", "claim-subject")
	operatorNoError(t, err)
	operatorEqual(t, "system notice is not an answer", status.ReplyID, "")
}
