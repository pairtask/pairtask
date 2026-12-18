package store_test

import (
	"errors"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// Only the host of a guest post chooses its recipients. Neither a named
// room copy nor a direct message to the person grants that discretion.
func TestGuestReadKeepsExplicitAudience(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	contact := f.contacts[0]
	f.post(t, "named-copy")
	p := f.db.PeerMessages()
	_, err := p.Queue(t.Context(), messaging.Outgoing{Contact: contact, ID: "person", Text: "private", Now: messageAt})
	pairOK(t, err)
	for _, id := range []string{"named-copy", "person"} {
		err := p.PeerAgentRead(t.Context(), contact, messaging.AgentRead{ID: id, Agent: "outsider"}, messageAt)
		pairEqual(t, errors.Is(err, messaging.ErrNotRecipient), true)
	}
	pairEqual(t, f.count(t, "SELECT count(*) FROM peer_agent_acks"), 0)
	read := messaging.AgentRead{ID: "named-copy", Agent: "worker"}
	pairOK(t, p.PeerAgentRead(t.Context(), contact, read, messageAt))
	pairEqual(t, f.count(t, "SELECT count(*) FROM peer_agent_acks"), 1)
}
