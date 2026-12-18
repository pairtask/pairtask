//go:build linux

package server

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
	"github.com/pairtask/pairtask/internal/store"
)

func signedServerReview(t *testing.T, db *store.Store, sender *peer.WorkspaceIdentity, m messaging.Message) messaging.Message {
	t.Helper()
	receiver, known, err := db.IdentityFingerprint(t.Context())
	operatorNoError(t, err)
	operatorEqual(t, "review receiver has an identity", known, true)
	pub, broker, err := ed25519.GenerateKey(nil)
	operatorNoError(t, err)
	cert := sender.Certify(signing.Cert{Kind: signing.KindBroker, Subject: "broker", Key: pub, Workspace: sender.Fingerprint(), NotBefore: m.CreatedAt.Add(-time.Hour), NotAfter: m.CreatedAt.Add(time.Hour)})
	link := protocol.PeerLink{Receiver: receiver, To: m.To, Review: m.Review}
	header := signing.Header{MessageID: m.ID, SenderKind: signing.SenderAgent, SenderID: m.From, Workspace: sender.Fingerprint(), Recipients: link.Recipients(), CreatedAt: m.CreatedAt, TextHash: signing.TextHash(m.Text)}
	m.Seal = signing.Sign(broker, []signing.Cert{cert}, sender.PublicKey(), header).Marshal()
	return m
}
