//go:build linux

package server

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// Both the Square and named rooms remain public when an author's direct
// operator quota is full. The operator copy is durable, not excluded.
func TestPublicReplySurvivesFullDirectSenderQuota(t *testing.T) {
	for _, scope := range []string{"", "alpha"} {
		t.Run("room="+scope, func(t *testing.T) { checkPublicReplyAtDirectQuota(t, scope) })
	}
}
func checkPublicReplyAtDirectQuota(t *testing.T, scope string) {
	f := roomFixture(t)
	author, _ := roomPeer(f, "alpha-one", 33)
	healthy, _ := roomPeer(f, "healthy", 33, "alpha")
	roomRecipients(t, roomOperator(f, roomOperatorMessage("parent", scope)), "alpha-one", "healthy")
	author.frame()
	healthy.frame()
	fillDirectQuota(t, author)
	msg := roomMessage("public-at-quota", "*")
	msg["in_reply_to"] = "parent"
	accepted := roomSend(author, msg)
	roomRecipients(t, accepted, "healthy", "operator")
	peerCopy := healthy.frame()
	operatorEqual(t, "healthy got public reply", peerCopy.text("message_id"), "public-at-quota")
	operatorEqual(t, "reply correlation", peerCopy.text("in_reply_to"), "parent")
	retry := roomSend(author, msg)
	roomRecipients(t, retry, "healthy", "operator")
	operatorEqual(t, "retry is repeated", sessionDecode[bool](t, retry, "repeated"), true)
	operatorEqual(t, "retry sequence stable", string(retry["seq"]), string(accepted["seq"]))
	checkQuotaPublicHistory(t, f, scope)
	checkDirectRefusal(t, roomSend(author, roomMessage("direct-overflow", "operator")))
	child := roomMessage("child", "*")
	child["in_reply_to"] = "public-at-quota"
	roomRecipients(t, roomSend(healthy, child), "alpha-one", "operator")
	operatorEqual(t, "child remains deliverable", author.frame().text("message_id"), "child")
}
func fillDirectQuota(t *testing.T, author *sessionProbe) {
	t.Helper()
	for i := 0; i < store.OperatorSenderMessages; i++ {
		roomRecipients(t, roomSend(author, roomMessage(fmt.Sprintf("direct-%02d", i), "operator")), "operator")
	}
}
func checkDirectRefusal(t *testing.T, r sessionWire) {
	t.Helper()
	operatorEqual(t, "direct refusal code", r.text("code"), "inbox_full")
	if !strings.Contains(r.text("detail"), "operator sender messages") {
		t.Fatalf("wrong bound: %s", sessionJSON(r))
	}
}
func checkQuotaPublicHistory(t *testing.T, f *operatorFixture, scope string) {
	t.Helper()
	var copies int
	operatorNoError(t, f.db.QueryRow("SELECT COUNT(*) FROM durable_inbox WHERE message_id='public-at-quota' AND agent_id='operator'").Scan(&copies))
	operatorEqual(t, "one operator row", copies, 1)
	for _, entry := range historyRead(f, 0, 0, 32).Entries {
		m := entry.Message
		if m.MessageID != "public-at-quota" {
			continue
		}
		operatorEqual(t, "history reply parent", m.InReplyTo, "parent")
		operatorEqual(t, "history scope", m.Room, scope)
		return
	}
	t.Fatal("public reply absent from operator history")
}

func TestPublicRowsDoNotConsumeDirectCountQuota(t *testing.T) {
	f := roomFixture(t)
	author, _ := roomPeer(f, "alpha-one", 33)
	for i := 0; i < store.OperatorSenderMessages; i++ {
		scope := ""
		if i%2 == 0 {
			scope = "alpha"
		}
		roomRecipients(t, roomSend(author, roomScope(fmt.Sprintf("public-%02d", i), scope)), "operator")
	}
	fillDirectQuota(t, author)
	status := managementReadStatus(f)
	operatorEqual(t, "all messages still pending", status.Unacknowledged, 2*store.OperatorSenderMessages)
	checkDirectRefusal(t, roomSend(author, roomMessage("direct-overflow", "operator")))
	roomRecipients(t, roomSend(author, roomScope("public-after-direct-quota", "alpha")), "operator")
}
func quotaPayload(m protocol.Message, size int) protocol.Message {
	m.Payload, _ = json.Marshal(strings.Repeat("x", size))
	return m
}
func TestPublicBytesDoNotConsumeDirectByteQuota(t *testing.T) {
	f := newOperatorFixture(t, os.Getuid(), "")
	a := f.peer("author", 7)
	publicAccepted(t, a, quotaPayload(publicMessage("large-public"), 600<<10), "operator")
	inboxSend(t, a, quotaPayload(inboxMessage("direct"), 300<<10))
	a.write(quotaPayload(inboxMessage("direct-overflow"), 300<<10))
	refused := a.read()
	operatorEqual(t, "direct byte refusal", refused.Code, "inbox_full")
	if !strings.Contains(refused.Detail, "operator sender bytes") {
		t.Fatalf("wrong bound: %s", refused.Detail)
	}
	publicAccepted(t, a, quotaPayload(publicMessage("another-large-public"), 600<<10), "operator")
}
func TestPublicPostsRespectWholeOperatorByteQuota(t *testing.T) {
	f := newOperatorFixture(t, os.Getuid(), "")
	a := f.peer("author", 7)
	// 13 x 600 KiB plus wire metadata fit; the next cannot fit in 8 MiB.
	for i := 0; i < 13; i++ {
		publicAccepted(t, a, quotaPayload(publicMessage(fmt.Sprintf("large-%02d", i)), 600<<10), "operator")
	}
	f.peer("healthy", 7)
	checkPublicQuotaAtomic(t, f, a, quotaPayload(publicMessage("whole-overflow"), 600<<10))
}
func checkPublicQuotaAtomic(t *testing.T, f *operatorFixture, a *operatorPeer, m protocol.Message) {
	t.Helper()
	entries, messages := f.count("durable_inbox"), f.count("messages")
	a.write(m)
	refused := a.read()
	operatorEqual(t, "whole byte refusal", refused.Code, "inbox_full")
	if !strings.Contains(refused.Detail, "operator inbox bytes") {
		t.Fatalf("wrong bound: %s", refused.Detail)
	}
	operatorEqual(t, "whole byte refusal stores no message", f.count("messages"), messages)
	operatorEqual(t, "whole byte refusal stores no partial recipient", f.count("durable_inbox"), entries)
}
func TestPublicPostsRespectGlobalAndRetainedLimits(t *testing.T) {
	for _, tc := range []struct{ name, sql, bound string }{
		{"global count", `INSERT INTO durable_messages(message_id,wire_bytes,storage_bytes) VALUES('global-fixture',1,1);
 WITH RECURSIVE n(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM n WHERE x<4096)
 INSERT INTO durable_inbox(message_id,agent_id,session_id) SELECT 'global-fixture','unrelated-'||x,'' FROM n;`, "global pending"},
		{"global bytes", fmt.Sprintf(`INSERT INTO durable_messages(message_id,wire_bytes,storage_bytes) VALUES('global-fixture',%d,1);
 INSERT INTO durable_inbox(message_id,agent_id,session_id) VALUES('global-fixture','unrelated','');`, store.MaxGlobalPendingBytes), "global pending bytes"},
		{"retained bytes", fmt.Sprintf(`INSERT INTO durable_messages(message_id,wire_bytes,storage_bytes) VALUES('retained-fixture',1,%d);`, store.MaxRetainedBytes), "retained bytes"},
	} {
		t.Run(tc.name, func(t *testing.T) { checkPublicGlobalLimit(t, tc.sql, tc.bound) })
	}
}
func checkPublicGlobalLimit(t *testing.T, sql, bound string) {
	t.Helper()
	f := newOperatorFixture(t, os.Getuid(), "")
	a := f.peer("author", 7)
	f.peer("healthy", 7)
	inboxExec(f, sql)
	entries := f.count("durable_inbox")
	a.write(publicMessage("overflow"))
	refused := a.read()
	operatorEqual(t, "global refusal", refused.Code, "inbox_full")
	if !strings.Contains(refused.Detail, bound) {
		t.Fatalf("want %s: %s", bound, refused.Detail)
	}
	operatorEqual(t, "no partial message", f.count("messages"), 0)
	operatorEqual(t, "no partial inbox", f.count("durable_inbox"), entries)
}
