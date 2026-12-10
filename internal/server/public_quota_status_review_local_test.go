//go:build linux

package server

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

type publicQuotaWireUsage struct {
	AgentID        string `json:"agent_id"`
	Unacknowledged int    `json:"unacknowledged"`
	Bytes          int    `json:"bytes"`
	Direct         *struct {
		Unacknowledged int `json:"unacknowledged"`
		Bytes          int `json:"bytes"`
	} `json:"direct"`
}

func TestPublicQuotaStatusSeparatesDirectChargeWithoutLosingBulkAck(t *testing.T) {
	f := newOperatorFixture(t, os.Getuid(), "")
	author := f.peer("author", 7)
	publicAccepted(t, author, quotaPayload(publicMessage("public"), 8<<10), "operator")
	direct := inboxSend(t, author, quotaPayload(inboxMessage("direct"), 1<<10))
	other := f.peer("public-only", 7)
	publicAccepted(t, other, publicMessage("other-public"), "author", "operator")
	author.read()
	checkPublicQuotaWire(t, f)
	// The same sender selection still includes both public and direct messages.
	operatorEqual(t, "received both rows", inboxReceived(f, "public", "direct").Stage, "adapter_received")
	inboxStage(t, author, "public", "adapter_received")
	inboxStage(t, author, "direct", "adapter_received")
	result, _ := managementAck(f, managementSelection("author", 0, direct.Seq, 256))
	operatorEqual(t, "bulk ack both rows", result.Acknowledged, 2)
	operatorEqual(t, "public-only sender remains pending", managementReadStatus(f).Unacknowledged, 1)
}
func checkPublicQuotaWire(t *testing.T, f *operatorFixture) {
	t.Helper()
	frame := managementCall(f, protocol.TypeOperatorInboxStatus, nil)
	var wire struct {
		Unacknowledged int                    `json:"unacknowledged"`
		Senders        []publicQuotaWireUsage `json:"senders"`
	}
	operatorNoError(t, json.Unmarshal(frame["inbox"], &wire))
	operatorEqual(t, "overall includes all traffic", wire.Unacknowledged, 3)
	operatorEqual(t, "public-only sender retained", len(wire.Senders), 2)
	var directBytes int
	operatorNoError(t, f.db.QueryRow("SELECT wire_bytes FROM durable_messages WHERE message_id='direct'").Scan(&directBytes))
	for _, u := range wire.Senders {
		checkPublicQuotaUsage(t, u, directBytes)
	}
}
func checkPublicQuotaUsage(t *testing.T, u publicQuotaWireUsage, directBytes int) {
	t.Helper()
	if u.Direct == nil {
		t.Fatalf("missing explicit direct quota charge for %q", u.AgentID)
	}
	if u.AgentID == "author" {
		operatorEqual(t, "author total", u.Unacknowledged, 2)
		operatorEqual(t, "direct count only", u.Direct.Unacknowledged, 1)
		operatorEqual(t, "direct bytes only", u.Direct.Bytes, directBytes)
		if u.Bytes <= u.Direct.Bytes {
			t.Fatal("public bytes missing from total")
		}
		return
	}
	operatorEqual(t, "public-only total", u.Unacknowledged, 1)
	operatorEqual(t, "explicit zero direct count", u.Direct.Unacknowledged, 0)
	operatorEqual(t, "explicit zero direct bytes", u.Direct.Bytes, 0)
}
