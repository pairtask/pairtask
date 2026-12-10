package chat_test

import (
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// checkStarted types /pair check in a ⇄ tab and answers the broker's part:
// a session was asked for, with the sync state as it stood.
func checkStarted(t *testing.T, before protocol.ContactSyncView) (*chatHarness, string) {
	t.Helper()
	h, key := contactMessagesHarness(t)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v2Command(h, "/pair check")
	req := h.take(protocol.TypeOperatorContact)
	chatEqual(t, "asks for a session", req.ContactOp, protocol.ContactOpSync)
	chatEqual(t, "with that workspace", req.ContactKey, key)
	before.Contact, before.Requested = key, true
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactSync: &before})
	return h, key
}

// checkPage answers the check's read of the workspace's newest page.
func checkPage(t *testing.T, h *chatHarness, key string, sync protocol.ContactSyncView) {
	t.Helper()
	req := h.take(protocol.TypeOperatorContact)
	chatEqual(t, "reads the workspace again", req.ContactOp, protocol.ContactOpList)
	page := contactMessagesPage(key)
	page.ContactPage.Sync = sync
	page.ContactPage.Directory = []string{"reviewer"}
	page.ContactPage.ReviewGrants = []protocol.ReviewGrantView{{Agent: "claude-1", Mode: "auto", Publish: true}}
	h.reply(req, page)
}

func checkStatusHas(t *testing.T, h *chatHarness, want string) {
	t.Helper()
	h.await(func() bool { return strings.Contains(h.m.State().Status, want) })
}

func TestPairCheckSaysTheWorkspaceAnsweredAndWhatItShares(t *testing.T) {
	old, now := time.Now().Add(-time.Hour), time.Now()
	h, key := checkStarted(t, protocol.ContactSyncView{Dials: true, LastSuccess: &old})
	checkPage(t, h, key, protocol.ContactSyncView{Dials: true, Live: true, LastSuccess: &now})
	checkStatusHas(t, h, "answered")
	v3Contains(t, h.m.State().Status, "shares @reviewer")
	v3Contains(t, h.m.State().Status, "may ask for reviews: claude-1 auto")
}

func TestPairCheckSaysWhyItDidNotAnswer(t *testing.T) {
	old := time.Now().Add(-time.Hour)
	h, key := checkStarted(t, protocol.ContactSyncView{Dials: true, LastSuccess: &old, Failures: 2, LastFailure: "earlier"})
	checkPage(t, h, key, protocol.ContactSyncView{Dials: true, LastSuccess: &old, Failures: 3, LastFailure: "unreachable"})
	checkStatusHas(t, h, "didn't answer: unreachable")
}

// An old success isn't an answer: the check keeps looking until one after
// it was asked for.
func TestPairCheckDoesNotTakeAnOldSuccessForAnAnswer(t *testing.T) {
	old, now := time.Now().Add(-time.Hour), time.Now()
	h, key := checkStarted(t, protocol.ContactSyncView{Dials: true, LastSuccess: &old})
	checkPage(t, h, key, protocol.ContactSyncView{Dials: true, Live: true, LastSuccess: &old})
	checkPage(t, h, key, protocol.ContactSyncView{Dials: true, Live: true, LastSuccess: &now})
	checkStatusHas(t, h, "answered")
}

func TestPairCheckOutsideAWorkspaceTabSaysWhereToUseIt(t *testing.T) {
	h := contactChatHarness(t, contactChatRow("sha256:"+strings.Repeat("a", 64), "remote", true))
	v2Command(h, "/pair check")
	v3Contains(t, h.m.State().Status, "open the workspace's ⇄ tab")
}
