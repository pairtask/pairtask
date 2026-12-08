//go:build linux

package server

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/store"
)

// full is the sender bound, written as the refusal writes it.
var full = fmt.Sprintf("%d/%d", store.OperatorSenderMessages, store.OperatorSenderMessages)

func TestInboxManagementRefusalIsVisibleWithoutAcceptingOrLeakingPayload(t *testing.T) {
	f := newOperatorFixture(t, os.Getuid(), "")
	a := f.peer("author", 5)
	for i := range store.OperatorSenderMessages {
		inboxSend(t, a, inboxMessage(fmt.Sprintf("full-%02d", i)))
	}
	owner := sessionOpen(f)
	mark := owner.snapshot().Mark
	a.write(inboxMessage("refused"))
	refusal := a.read()
	operatorEqual(t, "sender sees refusal", refusal.Code, "inbox_full")
	for _, want := range []string{"sender messages", full} {
		if !strings.Contains(refusal.Detail, want) {
			t.Fatalf("refusal lacks bound %q: %q", want, refusal.Detail)
		}
	}
	managementCheckRefusalEvents(t, owner, mark)
	var auditDetail, auditScope string
	operatorNoError(t, f.db.QueryRow("SELECT detail, scope FROM operator_audit WHERE action='send_refused' AND message_id='refused' AND result='rejected'").Scan(&auditDetail, &auditScope))
	if strings.Contains(auditDetail, "PRIVATE_INBOX_PAYLOAD") || !strings.Contains(auditDetail, full) {
		t.Fatalf("refusal audit must record bound without payload: %q", auditDetail)
	}
	if !strings.Contains(auditScope, "author") {
		t.Fatalf("refusal audit missing sender: %q", auditScope)
	}
	operatorEqual(t, "refused message never enters history", f.count("messages"), store.OperatorSenderMessages)
	operatorEqual(t, "refused message never enters durable inbox", f.count("durable_inbox"), store.OperatorSenderMessages)
	operatorEqual(t, "refusal never receipts existing work", inboxReceiptCount(f, "received_at"), 0)
	operatorEqual(t, "refusal never acknowledges existing work", inboxReceiptCount(f, "acknowledged_at"), 0)
}

func managementCheckRefusalEvents(t *testing.T, owner *sessionProbe, mark sessionMark) {
	t.Helper()
	refusals := 0
	for _, frame := range owner.barrier() {
		event := sessionCheckEvent(t, frame, &mark)
		if event.Kind != "send_refused" {
			continue
		}
		refusals++
		operatorEqual(t, "operator sees blocked sender", event.AgentID, "author")
		detail := sessionDecode[struct {
			Detail string `json:"detail"`
		}](t, frame, "event").Detail
		if !strings.Contains(detail, "sender messages") || !strings.Contains(detail, full) {
			t.Fatalf("operator refusal lacks quota explanation: %q", detail)
		}
		if strings.Contains(sessionJSON(frame), "PRIVATE_INBOX_PAYLOAD") {
			t.Fatal("refusal event leaked unaccepted payload")
		}
	}
	operatorEqual(t, "operator receives one refusal event", refusals, 1)
}

func TestInboxBulkAckRecoversSenderCapacityWithoutDeletingHistory(t *testing.T) {
	f := newOperatorFixture(t, os.Getuid(), "")
	a := f.peer("author", 5)
	var ids []string
	var upper uint64
	for i := range store.OperatorSenderMessages {
		id := fmt.Sprintf("recover-%02d", i)
		ids = append(ids, id)
		upper = inboxSend(t, a, inboxMessage(id)).Seq
	}
	for batch := range slices.Chunk(ids, 16) { // a receipt names at most a page of IDs
		operatorEqual(t, "receipt setup", inboxReceived(f, batch...).Stage, "adapter_received")
	}
	for _, id := range ids {
		inboxStage(t, a, id, "adapter_received")
	}
	a.write(inboxMessage("not-yet-free"))
	operatorEqual(t, "receipt alone does not free capacity", a.read().Code, "inbox_full")
	result, _ := managementAck(f, managementSelection("author", 0, upper, 256))
	operatorEqual(t, "all received rows acknowledged", result.Acknowledged, store.OperatorSenderMessages)
	for _, id := range ids {
		inboxStage(t, a, id, "agent_acknowledged")
	}
	inboxSend(t, a, inboxMessage("capacity-recovered"))
	status := managementReadStatus(f)
	operatorEqual(t, "only new message is pending", status.Unacknowledged, 1)
	operatorEqual(t, "ack does not delete durable history", status.Retained.Messages, store.OperatorSenderMessages+1)
	page := inboxReadPage(f, 0, 0, 32)
	operatorEqual(t, "only unacknowledged message replays", len(page.Messages), 1)
	operatorEqual(t, "new message remains replayable", page.Messages[0].MessageID, "capacity-recovered")
}
