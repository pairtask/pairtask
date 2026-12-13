//go:build linux

package server

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestPairedRequestStatusTracksOwnRequestAcrossReplyAndReconnect(t *testing.T) {
	f := pairedClaimSetup(t)
	id := "claim-subject"
	check := func(p *sessionProbe) *protocol.PairedRequestStatus {
		t.Helper()
		r, _ := p.request(protocol.TypeRequestStatusGet, map[string]any{"message_id": id})
		operatorEqual(t, "status response", r.text("type"), protocol.TypeRequestStatusResult)
		if len(r["request_status"]) == 0 {
			return nil
		}
		return sessionDecode[*protocol.PairedRequestStatus](t, r, "request_status")
	}
	stranger := &sessionProbe{operatorPeer: f.sender.f.peer("bystander", protocol.Version)}
	if r := check(stranger); r != nil {
		t.Fatalf("another sender saw status: %+v", r)
	}
	before := check(f.asker)
	if before == nil {
		t.Fatal("original sender has no request status")
	}
	operatorEqual(t, "paired workspace", before.Workspace, f.sender.key)
	operatorEqual(t, "unanswered request", before.ReplyID, "")
	operatorEqual(t, "original message", before.MessageID, id)
	f.worker.write(protocol.Message{Type: protocol.TypeMsg, To: "asker", InReplyTo: f.localID, MessageID: "answer", Durable: true, AckRequested: true, Payload: []byte(`{"text":"done"}`)})
	operatorEqual(t, "reply accepted", f.worker.read().Stage, protocol.StageAccepted)
	answer := f.asker.read()
	operatorEqual(t, "original request correlation", answer.InReplyTo, id)
	roomDisconnect(f.sender.f.operatorFixture, f.asker, "asker")
	again, _ := roomPeer(f.sender.f.operatorFixture, "asker", protocol.Version)
	after := check(again)
	if after == nil {
		t.Fatal("request status missing after reconnect")
	}
	operatorEqual(t, "first correlated reply", after.ReplyID, answer.MessageID)
	operatorEqual(t, "delivery timestamp present", after.DeliveredAt != nil, true)
	operatorEqual(t, "delivery state", after.Delivery, "delivered")
}
