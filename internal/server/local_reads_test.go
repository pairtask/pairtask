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
	requireLocalReads(t, "delivered, not yet read", unread, []string{agentID}, nil)

	acknowledgeRemoteAgent(t, agent, got.MessageID)
	read := receiver.awaitRemoteView(t, func(m protocol.ContactMessageView) bool {
		return m.ID == "to-local-agent" && len(m.LocalAcks) == 1
	})
	requireLocalReads(t, "read", read, []string{agentID}, []string{agentID})

	sent := sender.awaitRemoteView(t, func(m protocol.ContactMessageView) bool { return m.ID == "to-local-agent" })
	requireLocalReads(t, "a sent message", sent, nil, nil)
}

// requireLocalReads checks a view's local readers and acknowledgments;
// nil wants the field absent.
func requireLocalReads(t *testing.T, label string, view protocol.ContactMessageView, agents, acks []string) {
	t.Helper()
	if !slices.Equal(view.LocalAgents, agents) || !slices.Equal(view.LocalAcks, acks) {
		t.Fatalf("%s: agents %v acks %v, want %v %v", label, view.LocalAgents, view.LocalAcks, agents, acks)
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
	requireLocalReads(t, "to the operator", view, nil, nil)
}
