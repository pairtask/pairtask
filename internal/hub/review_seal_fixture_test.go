package hub

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/chatcmd"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

func reviewHubFixture(t *testing.T) (*Hub, string, *brokerKey) {
	t.Helper()
	local, remote := newTestHub(t), newTestHub(t)
	messageSyncEqual(t, local.loadIdentity(t.Context()), "")
	messageSyncEqual(t, remote.loadIdentity(t.Context()), "")
	key := remoteHubContactWithKey(t, local, 1, remote.identity.Fingerprint())
	return local, key, newBrokerKey(remote.identity, time.Now())
}

func signedOperatorReview(t *testing.T, h *Hub, contact string, m messaging.Message) messaging.Message {
	t.Helper()
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpReviewAsk, MessageID: m.ID, ContactKey: h.identity.Fingerprint(), ContactTo: m.To, ContactText: m.Text, ReviewAsk: store.AskView(m.Review)}
	header := chatcmd.SealHeader(msg, contact, m.CreatedAt)
	m.Seal = foreignContactPersonSeal(t, h, contact, header).Marshal()
	return m
}
