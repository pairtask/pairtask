package store_test

import (
	"crypto/ed25519"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

func messageRoot(n int) ed25519.PrivateKey {
	seed := sha256.Sum256([]byte(fmt.Sprintf("test workspace %d", n)))
	return ed25519.NewKeyFromSeed(seed[:])
}

func messageWorkspace(n int) string {
	return signing.KeyID(messageRoot(n).Public().(ed25519.PublicKey))
}

// Sign after setting all pins and policy flags. Sequence numbers are assigned
// by the queue and are outside the sender's seal.
func signedAsk(m messaging.Message, sender int, receiver string) messaging.Message {
	root, leaf := messageRoot(sender), messageRoot(-1)
	workspace := messageWorkspace(sender)
	kind, id, certKind := signing.SenderAgent, m.From, signing.KindBroker
	if id == "" {
		kind, id, certKind = signing.SenderOperator, protocol.OperatorID, signing.KindDevice
	}
	cert := signing.Issue(root, signing.Cert{Kind: certKind, Subject: "fixture", Key: leaf.Public().(ed25519.PublicKey), Workspace: workspace, NotBefore: m.CreatedAt.Add(-time.Hour), NotAfter: m.CreatedAt.Add(time.Hour)})
	link := protocol.PeerLink{Receiver: receiver, To: m.To, Operator: m.Operator, Review: m.Review}
	header := signing.Header{MessageID: m.ID, SenderKind: kind, SenderID: id, Workspace: workspace, Recipients: link.Recipients(), CreatedAt: m.CreatedAt, TextHash: signing.TextHash(m.Text)}
	m.Seal = signing.Sign(leaf, []signing.Cert{cert}, root.Public().(ed25519.PublicKey), header).Marshal()
	return m
}
