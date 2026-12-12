package chat_test

import (
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Normal contact events are emitted on send or delivery. New waiting
// notices must not rely on an unrelated pairing change to surface or clear.
func TestContactWaitingNoticeFollowsDurableContactEvents(t *testing.T) {
	h, key := contactMessagesHarness(t)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	queuedAt := time.Now().Add(-3 * time.Minute)
	row := contactChatRow(key, "remote", true)
	row.Summary = &protocol.PairingContactSummary{
		Waiting: &protocol.WaitingView{Queued: 1, Since: queuedAt},
		Sync: protocol.ContactSyncView{
			Dials: true, FailingSince: &queuedAt, LastFailure: "relay timed out",
		},
	}
	refreshWaitContact(t, h, row)
	v3Contains(t, h.m.State().Status, "relay timed out")
	v3Contains(t, holdTab(h, key), " •")

	row.Summary = &protocol.PairingContactSummary{}
	refreshWaitContact(t, h, row)
	chatEqual(t, "notice cleared on delivery", strings.Contains(holdTab(h, key), "•"), false)
}

func refreshWaitContact(t *testing.T, h *chatHarness, row protocol.PairingContactView) {
	t.Helper()
	h.wire.in <- protocol.Message{Type: protocol.TypeEvent, Event: &protocol.SessionEvent{
		Kind: protocol.EventContactMessagesChanged, ContactKey: row.IdentityKey,
		Watermark: protocol.Watermark{Epoch: "epoch", Revision: h.m.State().Revision + 1},
	}}
	page := contactMessagesPage(row.IdentityKey)
	page.ContactPage.Waiting, page.ContactPage.Sync = row.Summary.Waiting, row.Summary.Sync
	h.reply(h.take(protocol.TypeOperatorContact), page)
	h.await(func() bool { return h.m.State().InFlight == 0 })
}

func TestContactWaitingNoticeAppearsWhileTheChatIsIdle(t *testing.T) {
	h, key := contactMessagesHarness(t)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	now := time.Now()
	queuedAt := now.Add(-2*time.Minute + 1500*time.Millisecond)
	row := contactChatRow(key, "remote", true)
	row.Summary = &protocol.PairingContactSummary{
		Waiting: &protocol.WaitingView{Queued: 1, Since: queuedAt},
		Sync: protocol.ContactSyncView{
			Dials: true, FailingSince: &now, LastFailure: "relay timed out",
		},
	}
	refreshWaitContact(t, h, row)
	chatEqual(t, "fresh outbound message is quiet", strings.Contains(h.m.State().Status, "relay timed out"), false)
	// The timer should ask for fresher state without receiving any new broker event.
	h.reply(pairingChatRequest(h, "list"), contactChatReply(row))
	h.await(func() bool { return strings.Contains(h.m.State().Status, "relay timed out") })
	v3Contains(t, h.m.State().Status, "delivery unconfirmed")
	v3Contains(t, holdTab(h, key), " •")
}

func TestContactWaitingNoticeDoesNotImmediatelyRetryAReadFailure(t *testing.T) {
	h, key := contactMessagesHarness(t)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	row := contactChatRow(key, "remote", true)
	row.Summary = &protocol.PairingContactSummary{
		Waiting: &protocol.WaitingView{Queued: 1, Since: time.Now().Add(-2*time.Minute + 500*time.Millisecond)},
	}
	refreshWaitContact(t, h, row)
	check := pairingChatRequest(h, "list")
	h.reply(check, protocol.Message{Type: protocol.TypeError, Code: protocol.ErrInternal, Detail: "temporary read failure"})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	requireNoImmediatePairingRetry(t, h)
}

func requireNoImmediatePairingRetry(t *testing.T, h *chatHarness) {
	t.Helper()
	grace := time.NewTimer(150 * time.Millisecond)
	defer grace.Stop()
	for {
		select {
		case msg := <-h.results:
			h.input(msg)
		case req := <-h.wire.writes:
			if req.Type == protocol.TypeOperatorPairing {
				t.Fatal("immediately retried the failed waiting check")
			}
			h.intake(req)
		case <-grace.C:
			return
		}
	}
}
