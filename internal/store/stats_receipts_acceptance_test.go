package store_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

func TestStatsReceiptsSurviveReconnectAndUseReceiptTime(t *testing.T) {
	f := workspaceStore(t)
	ctx := context.Background()
	routingRegister(t, f.db, "target", "quiet")
	sentAt := time.Now().UTC().Add(-25 * time.Hour)
	statsLocal(t, f.db, statsSend{"old", "sender", "target", "", sentAt, []string{"target"}})

	first := protocol.Recipient{AgentID: "target", SessionID: "session-target"}
	ack := func(recipient protocol.Recipient, stage string) {
		t.Helper()
		_, err := f.db.Acknowledge(ctx, store.Acknowledgment{
			MessageID: "old", Recipient: recipient, Stage: stage, ProtocolVersion: protocol.Version,
		})
		pairOK(t, err)
	}
	ack(first, protocol.StageAdapterReceived)

	second := protocol.Recipient{AgentID: "target", SessionID: "reconnected-target"}
	pending, err := f.db.ClaimPendingFor(ctx, second, protocol.Version)
	pairOK(t, err)
	pairEqual(t, len(pending), 1)
	pairEqual(t, pending[0].MessageID, "old")
	during := statsNow(t, f.db, time.Now())
	pairEqual(t, during.Accepted, 0)
	pairEqual(t, during.PayloadBytes, int64(len(`{"text":"hé"}`)))
	pairEqual(t, during.Inboxes[0].AgentID, "target")
	pairEqual(t, during.Inboxes[0].Pending, 1)
	pairEqual(t, during.Inboxes[0].OldestAt != nil && during.Inboxes[0].OldestAt.Equal(sentAt), true)

	ack(second, protocol.StageAdapterReceived)
	ack(second, protocol.StageAgentAcknowledged)
	ack(second, protocol.StageAgentAcknowledged)
	after := statsNow(t, f.db, time.Now())
	pairEqual(t, after.Accepted, 0)
	pairEqual(t, after.Acked, 1)
	pairEqual(t, after.PayloadBytes, during.PayloadBytes)
	pairEqual(t, after.Inboxes[0].Pending, 0)
	target := slices.IndexFunc(after.Agents, func(a protocol.StatsAgent) bool { return a.AgentID == "target" })
	if target < 0 {
		t.Fatal("target is missing from agent stats")
	}
	pairEqual(t, after.Agents[target].Received, 1)
	pairEqual(t, after.Agents[target].Acked, 1)
	pairEqual(t, slices.Contains(after.Agents, protocol.StatsAgent{AgentID: "quiet"}), true)
}

func TestStatsExcludesAnInboundReviewRefusalFromAcceptedTraffic(t *testing.T) {
	db, contact := messageFixture(t)
	routingRegister(t, db, "reviewer")
	request := remoteAsk("refused-stats-review")
	refusedReviewAnswer(t, db, contact, request)

	stats := statsNow(t, db, messageAt.Add(time.Hour))
	pairEqual(t, stats.Accepted, 0)
	pairEqual(t, stats.RoutesTotal, 0)
	pairEqual(t, stats.Refused, 0)
}

func TestStatsReceivedCountsDurableCopiesOnly(t *testing.T) {
	f := workspaceStore(t)
	ctx := context.Background()
	routingRegister(t, f.db, "target")
	recipient := protocol.Recipient{AgentID: "target", SessionID: "session-target"}
	now := time.Now().UTC()
	msg := protocol.Message{
		Type: protocol.TypeMsg, Seq: 1, TS: &now, From: "sender", To: "target",
		MessageID: "non-durable", Origin: protocol.OriginAgent, AckRequested: true,
		Payload: []byte(`{"text":"non-durable"}`),
	}
	pairOK(t, f.db.PersistMessage(ctx, msg, "session-sender", []protocol.Recipient{recipient}))
	_, err := f.db.Acknowledge(ctx, store.Acknowledgment{
		MessageID: msg.MessageID, Recipient: recipient, Stage: protocol.StageAdapterReceived,
		ProtocolVersion: protocol.Version,
	})
	pairOK(t, err)

	stats := statsNow(t, f.db, time.Now())
	pairEqual(t, stats.Accepted, 1)
	pairEqual(t, stats.PayloadBytes, int64(0))
	pairEqual(t, slices.Contains(stats.Agents, protocol.StatsAgent{AgentID: "target"}), true)
}
