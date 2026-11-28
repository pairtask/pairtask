//go:build linux

package server

import (
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// TestLocalReadsFollowTheAgentHereThatReadsIt (#488): a message from a
// peer to an agent on this side lists that agent in local_agents, unread,
// until it acknowledges; the sender's own view carries neither field.
func TestLocalReadsFollowTheAgentHereThatReadsIt(t *testing.T) {
	p := newInstantPair(t)
	sides := p.sides()
	sender, receiver := sides[0], sides[1]
	const agentID = "local-reader"
	agent := receiver.f.peer(agentID, 12)
	receiver.shareRemoteAgents(t, agentID)
	sender.sendRemoteAgents(t, "to-local-agent", agentID)
	got := agent.read()

	unread := receiver.awaitRemoteView(t, func(m protocol.ContactMessageView) bool {
		return m.ID == "to-local-agent" && m.Direction == messaging.DirIn
	})
	if !slices.Equal(unread.LocalAgents, []string{agentID}) || len(unread.LocalAcks) != 0 {
		t.Fatalf("delivered, not yet read: agents %v acks %v", unread.LocalAgents, unread.LocalAcks)
	}

	acknowledgeRemoteAgent(t, agent, got.MessageID)
	read := receiver.awaitRemoteView(t, func(m protocol.ContactMessageView) bool {
		return m.ID == "to-local-agent" && len(m.LocalAcks) == 1
	})
	if !slices.Equal(read.LocalAgents, []string{agentID}) || !slices.Equal(read.LocalAcks, []string{agentID}) {
		t.Fatalf("read: agents %v acks %v", read.LocalAgents, read.LocalAcks)
	}

	sent := sender.awaitRemoteView(t, func(m protocol.ContactMessageView) bool { return m.ID == "to-local-agent" })
	if sent.LocalAgents != nil || sent.LocalAcks != nil {
		t.Fatalf("a sent message reports local reads: %v %v", sent.LocalAgents, sent.LocalAcks)
	}
}

// TestLocalReadsLeaveOutTheOperator: a message to the operator went to no
// agent here, so it has no local readers at all.
func TestLocalReadsLeaveOutTheOperator(t *testing.T) {
	p := newInstantPair(t)
	sides := p.sides()
	sender, receiver := sides[0], sides[1]
	r := sender.f.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpSend, ContactKey: sender.key, ContactText: "to their operator", MessageID: "to-operator"})
	operatorEqual(t, "operator send accepted", r.Type, protocol.TypeOperatorContactResult)
	view := receiver.awaitRemoteView(t, func(m protocol.ContactMessageView) bool {
		return m.ID == "to-operator" && m.Direction == messaging.DirIn
	})
	if view.LocalAgents != nil || view.LocalAcks != nil {
		t.Fatalf("the operator counted as a local agent: %v %v", view.LocalAgents, view.LocalAcks)
	}
}
