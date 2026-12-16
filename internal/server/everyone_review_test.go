//go:build linux

package server

import (
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"testing"
)

// One shared send is one history entry and one import even after replay.
// An agent receipt must never mark the person's copy read.
func TestEveryoneDistinctReceipts(t *testing.T) {
	sides := newInstantPair(t).sides()
	from, to := sides[0], sides[1]
	agent := to.f.peer("worker", protocol.Version)
	before := from.f.h.MessageSyncStatus(from.key).LastSuccess
	to.shareRemoteAgents(t, "worker")
	directoryWaitRound(t, from, before)
	owner := sessionOpen(from.f.operatorFixture)
	owner.snapshot()
	f := &pairedMentionsFixture{from.f, owner, from.key}
	const id = "shared-receipts"
	req := pairedMentionsRequest(from.key, id)
	req["contact_to"] = []string{"worker"}
	req["contact_operator"] = true
	req["contact_text"] = "remote operator question"
	pairedMentionsSend(t, f, req)
	pairedMentionsSend(t, f, req)
	got := agent.read()
	requireRemoteOperatorDelivery(t, got, to.key)
	acknowledgeRemoteAgent(t, agent, got.MessageID)
	sent := from.awaitRemoteView(t, func(v protocol.ContactMessageView) bool { return v.ID == id && len(v.AgentAcks) == 1 })
	if sent.ReadAt != nil {
		t.Fatal("agent acknowledged for person")
	}
	received := to.awaitRemoteView(t, func(v protocol.ContactMessageView) bool { return v.ID == id })
	operatorEqual(t, "operator unread", received.State, messaging.StateReceived)
	operatorEqual(t, "operator ack independent", received.AckState, protocol.AckNeeded)
	delete(req, "contact_operator")
	changed, _ := owner.request(protocol.TypeOperatorContact, req)
	operatorEqual(t, "same ID cannot lose person", changed.text("code"), protocol.ErrContactRefused)
	var count int
	operatorNoError(t, to.f.db.QueryRow("SELECT count(*) FROM remote_imports WHERE remote_id=?", id).Scan(&count))
	operatorEqual(t, "one import", count, 1)
	operatorNoError(t, to.f.db.QueryRow("SELECT count(*) FROM peer_messages WHERE message_id=?", id).Scan(&count))
	operatorEqual(t, "one history row", count, 1)
}
