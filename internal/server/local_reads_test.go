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
	requireLocalReads(t, "delivered, not yet read", unread, localReadsWant{agents: []string{agentID}})

	acknowledgeRemoteAgent(t, agent, got.MessageID)
	read := receiver.awaitRemoteView(t, func(m protocol.ContactMessageView) bool {
		return m.ID == "to-local-agent" && len(m.LocalAcks) == 1
	})
	requireLocalReads(t, "read", read, localReadsWant{agents: []string{agentID}, acks: []string{agentID}})

	sent := sender.awaitRemoteView(t, func(m protocol.ContactMessageView) bool { return m.ID == "to-local-agent" })
	requireLocalReads(t, "a sent message", sent, localReadsWant{})
}

// localReadsWant is a view's expected local readers and acknowledgments;
// nil wants the field absent.
type localReadsWant struct{ agents, acks []string }

func requireLocalReads(t *testing.T, label string, view protocol.ContactMessageView, want localReadsWant) {
	t.Helper()
	if !slices.Equal(view.LocalAgents, want.agents) || !slices.Equal(view.LocalAcks, want.acks) {
		t.Fatalf("%s: agents %v acks %v, want %v %v", label, view.LocalAgents, view.LocalAcks, want.agents, want.acks)
	}
}

// TestLocalReadsLeaveOutTheOperator: a message to the operator went to no
// agent here, so it has no local readers at all.
func TestLocalReadsLeaveOutTheOperator(t *testing.T) {
	p := newInstantPair(t)
	sides := p.sides()
	sender, receiver := sides[0], sides[1]
	r := sender.f.signedSend(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpSend, ContactKey: sender.key, ContactText: "to their operator", MessageID: "to-operator"})
	operatorEqual(t, "operator send accepted", r.Type, protocol.TypeOperatorContactResult)
	view := receiver.awaitRemoteView(t, func(m protocol.ContactMessageView) bool {
		return m.ID == "to-operator" && m.Direction == messaging.DirIn
	})
	requireLocalReads(t, "to the operator", view, localReadsWant{})
}
