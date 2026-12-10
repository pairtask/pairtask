package chat_test

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestPairCheckAcceptsARoundThatFinishesBeforeTheSyncReply(t *testing.T) {
	h, key := contactMessagesHarness(t)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v2Command(h, "/pair check")
	req := h.take(protocol.TypeOperatorContact)
	chatEqual(t, "check request", req.ContactOp, protocol.ContactOpSync)
	// A live link can finish a round after the request but before the
	// broker has constructed the ContactOpSync response. Its timestamp
	// is already fresh even if the first page carries the same value.
	now := time.Now()
	completed := protocol.ContactSyncView{Contact: key, Requested: true, Dials: true, Live: true, LastSuccess: &now}
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactSync: &completed})
	checkPage(t, h, key, completed)
	checkStatusHas(t, h, "answered")
}

func TestPairCheckReportsBothShareDirectionsAndFullReviewPermission(t *testing.T) {
	old, now := time.Now().Add(-time.Hour), time.Now()
	h, key := checkStarted(t, protocol.ContactSyncView{Dials: true, LastSuccess: &old})
	req := h.take(protocol.TypeOperatorContact)
	page := contactMessagesPage(key)
	page.ContactPage.Sync = protocol.ContactSyncView{Dials: true, Live: true, LastSuccess: &now}
	page.ContactPage.Directory = []string{"their-agent"}
	page.ContactPage.Shared = []string{"our-agent"}
	page.ContactPage.ReviewGrants = []protocol.ReviewGrantView{{Agent: "our-agent", Mode: "auto", Publish: true, Formal: true}}
	h.reply(req, page)
	checkStatusHas(t, h, "answered")
	status := h.m.State().Status
	v3Contains(t, status, "@their-agent")
	v3Contains(t, status, "@our-agent")
	v3Contains(t, status, "auto")
	v3Contains(t, status, "publish")
	v3Contains(t, status, "formal")
}

func TestPairCheckLateResponseCannotReplaceNewerCheck(t *testing.T) {
	h, key := contactMessagesHarness(t)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v2Command(h, "/pair check")
	first := h.take(protocol.TypeOperatorContact)
	v2Command(h, "/pair check")
	second := h.take(protocol.TypeOperatorContact)
	old, now := time.Now().Add(-time.Hour), time.Now()
	h.reply(second, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactSync: &protocol.ContactSyncView{Contact: key, Requested: true, Dials: true, LastSuccess: &old}})
	checkPage(t, h, key, protocol.ContactSyncView{Dials: true, Live: true, LastSuccess: &now})
	checkStatusHas(t, h, "answered")
	result := h.m.State().Status
	h.reply(first, protocol.Message{Type: protocol.TypeError, Code: protocol.ErrContactRefused, Detail: "obsolete check refusal"})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	chatEqual(t, "late first response keeps newest result", h.m.State().Status, result)
}
