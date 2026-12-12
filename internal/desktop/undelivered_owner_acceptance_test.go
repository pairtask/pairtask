package desktop

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/protocol"
)

const offlineWorkspaceKey = "workspace-amber"
const offlineWorkspaceName = "Amber"
const offlineSyncFailure = "relay connection refused"

func TestOwnerSendReportsWaitingForOfflineWorkspace(t *testing.T) {
	broker := newOfflineWorkspace()
	client := desktopSpaceMCP(t, inboxDeliveryNode(t, broker.answer))
	out := offlineTool(t, client, "send", SendArgs{To: offlineWorkspaceName, Text: "Please review this change"})
	if out.Message.State != "queued" || broker.sends.Load() != 1 {
		t.Fatalf("send through offline broker = %+v, writes = %d", out.Message, broker.sends.Load())
	}
	if strings.TrimSpace(out.Waiting) == "" {
		t.Fatal("queued send gave no visible waiting status")
	}
}

func TestOwnerToolReportsOldQueuedWorkOnce(t *testing.T) {
	broker := newOfflineWorkspace()
	client := desktopSpaceMCP(t, inboxDeliveryNode(t, broker.answer))
	offlineTool(t, client, "whoami", nil).checkUndelivered(t, broker.oldest)
	offlineTool(t, client, "whoami", nil).checkQuiet(t)
	broker.recovered.Store(true)
	offlineTool(t, client, "whoami", nil).checkQuiet(t)
}

func TestOwnerWaitInboxReportsOldQueuedWorkByConsumer(t *testing.T) {
	broker := newOfflineWorkspace()
	client := desktopSpaceMCP(t, inboxDeliveryNode(t, broker.answer))
	alice := WaitArgs{Consumer: "alice", TimeoutSeconds: 1}
	bob := WaitArgs{Consumer: "bob", TimeoutSeconds: 1}
	offlineTool(t, client, "wait_inbox", alice).checkUndelivered(t, broker.oldest)
	offlineTool(t, client, "wait_inbox", alice).checkQuiet(t)
	offlineTool(t, client, "wait_inbox", bob).checkUndelivered(t, broker.oldest)
}

type offlineOwnerResult struct {
	Message     protocol.ContactMessageView `json:"message"`
	Waiting     string                      `json:"waiting"`
	Ready       bool                        `json:"ready"`
	Undelivered []offlineOwnerNotice        `json:"undelivered"`
}

type offlineOwnerNotice struct {
	Contact  string    `json:"contact"`
	Name     string    `json:"name"`
	Count    int       `json:"count"`
	OldestAt time.Time `json:"oldest_at"`
	Why      string    `json:"why"`
}

func offlineTool(t *testing.T, client *mcp.ClientSession, name string, args any) offlineOwnerResult {
	t.Helper()
	res := desktopSpaceTool(t, client, name, args)
	data, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var out offlineOwnerResult
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%s result %s: %v", name, data, err)
	}
	return out
}

func (out offlineOwnerResult) checkUndelivered(t *testing.T, oldest time.Time) {
	t.Helper()
	if len(out.Undelivered) != 1 {
		t.Fatalf("undelivered = %+v, want one notice for %s", out.Undelivered, offlineWorkspaceName)
	}
	got := out.Undelivered[0]
	if got.Contact != offlineWorkspaceKey || got.Name != offlineWorkspaceName {
		t.Fatalf("notice names %q (%s), want %q (%s)", got.Name, got.Contact, offlineWorkspaceName, offlineWorkspaceKey)
	}
	if got.Count != 1 || !got.OldestAt.Equal(oldest) {
		t.Fatalf("notice reports %d since %v, want one since %v", got.Count, got.OldestAt, oldest)
	}
	if !strings.Contains(got.Why, offlineSyncFailure) {
		t.Fatalf("notice reason %q, want it to contain %q", got.Why, offlineSyncFailure)
	}
	if out.Ready {
		t.Fatal("outbound queue reported as an incoming message")
	}
}

func (out offlineOwnerResult) checkQuiet(t *testing.T) {
	t.Helper()
	if len(out.Undelivered) != 0 {
		t.Fatalf("unexpected undelivered notice: %+v", out.Undelivered)
	}
}

type offlineWorkspace struct {
	oldest    time.Time
	recovered atomic.Bool
	sends     atomic.Int32
}

func newOfflineWorkspace() *offlineWorkspace {
	return &offlineWorkspace{oldest: time.Now().UTC().Truncate(time.Second).Add(-3 * time.Minute)}
}

func (b *offlineWorkspace) answer(req protocol.Message) protocol.Message {
	sync := b.sync()
	if req.Type == protocol.TypeOperatorPairing {
		return protocol.Message{Type: protocol.TypeOperatorPairingResult, PairingResult: &protocol.PairingSnapshot{
			Contacts: []protocol.PairingContactView{{
				IdentityKey: offlineWorkspaceKey, Name: offlineWorkspaceName, Confirmed: true, Joined: true, Dials: true,
				Summary: b.summary(sync),
			}},
		}}
	}
	switch req.ContactOp {
	case protocol.ContactOpSend:
		b.sends.Add(1)
		sent := offlineOutbound("just-sent", 4, b.oldest.Add(3*time.Minute), "queued")
		return protocol.Message{Type: protocol.TypeOperatorContactResult, ContactMessage: &sent}
	case protocol.ContactOpSync:
		return protocol.Message{Type: protocol.TypeOperatorContactResult, ContactSync: &sync}
	case protocol.ContactOpList:
		page := b.page(req.ContactAfter, sync)
		return protocol.Message{Type: protocol.TypeOperatorContactResult, ContactPage: &page}
	default:
		return protocol.Message{Type: protocol.TypeError, Detail: "unexpected offline fixture request"}
	}
}

func (b *offlineWorkspace) summary(sync protocol.ContactSyncView) *protocol.PairingContactSummary {
	summary := &protocol.PairingContactSummary{Sync: sync}
	if !b.recovered.Load() {
		summary.Waiting = &protocol.WaitingView{Queued: 1, Since: b.oldest}
	}
	return summary
}

func (b *offlineWorkspace) sync() protocol.ContactSyncView {
	lastAttempt := b.oldest.Add(time.Minute)
	if b.recovered.Load() {
		return protocol.ContactSyncView{Contact: offlineWorkspaceKey, Dials: true, Live: true, LastSuccess: &lastAttempt}
	}
	return protocol.ContactSyncView{
		Contact: offlineWorkspaceKey, Dials: true, LastAttempt: &lastAttempt,
		LastFailure: offlineSyncFailure, Failures: 2, FailingSince: &lastAttempt,
	}
}

func (b *offlineWorkspace) page(after *int64, sync protocol.ContactSyncView) protocol.ContactMessagePage {
	state := "queued"
	if b.recovered.Load() {
		state = "delivered"
	}
	return protocol.ContactMessagePage{
		Contact: offlineWorkspaceKey, PagedAfter: after, Sync: sync,
		Messages: []protocol.ContactMessageView{
			offlineOutbound("recent", 3, b.oldest.Add(2*time.Minute), state),
			offlineOutbound("old", 2, b.oldest, state),
			offlineOutbound("delivered", 1, b.oldest.Add(-time.Minute), "delivered"),
		},
	}
}

func offlineOutbound(id string, cursor int64, created time.Time, state string) protocol.ContactMessageView {
	msg := protocol.ContactMessageView{
		ID: id, Contact: offlineWorkspaceKey, Direction: "out", CreatedAt: created, Cursor: cursor, State: state,
	}
	if state == "delivered" {
		msg.DeliveredAt = &created
	}
	return msg
}
