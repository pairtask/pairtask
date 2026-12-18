package hub

import (
	"context"
	"crypto/sha256"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

func TestPairStatusSummaryAcceptanceSnapshotUsesStoredReviewsAndSync(t *testing.T) {
	h, key, broker := reviewHubFixture(t)
	ctx := context.Background()
	remoteHubClient(t, h, "reviewer", 14)
	remoteHubShare(t, h, key, "reviewer")
	now := time.Now()
	_, err := h.store.PeerMessages().SetReviewGrant(ctx, key, store.ReviewGrantChange{Agents: []string{"reviewer"}, Mode: store.ReviewAsk, Now: now})
	messageWorkerOK(t, err)
	m := messaging.Message{CreatedAt: now, Text: "from the paired workspace", ID: "pending-review", N: 1, From: "remote-agent", To: []string{"reviewer"}, Review: &messaging.ReviewAsk{Forge: "github", Repository: "pairtask/pairtask", Change: "256", Base: "base", Head: "head"}}
	m.Seal = broker.seal(h.identity.Fingerprint(), m)
	answer, err := h.store.PeerMessages().Accept(ctx, key, m, now)
	messageWorkerOK(t, err)
	messageSyncEqual(t, answer.Stored, true)
	h.recordSync(key, "dial timeout", false)
	snapshot := &protocol.PairingSnapshot{}
	messageWorkerOK(t, h.contactsSnapshot(ctx, snapshot))
	if len(snapshot.Contacts) != 1 || snapshot.Contacts[0].Summary == nil {
		t.Fatalf("contact summary missing: %+v", snapshot.Contacts)
	}
	s := snapshot.Contacts[0].Summary
	messageSyncEqual(t, s.ReviewsAwaiting, 1)
	messageSyncEqual(t, s.Sync.LastFailure, "dial timeout")
	messageSyncEqual(t, s.Sync.Failures, 1)
	_, err = h.store.DecideRemoteReview(ctx, store.RemoteDecision{Contact: key, RemoteID: "pending-review", Approve: false, Now: now})
	messageWorkerOK(t, err)
	messageWorkerOK(t, h.contactsSnapshot(ctx, snapshot))
	messageSyncEqual(t, snapshot.Contacts[0].Summary.ReviewsAwaiting, 0)
}

func TestPairStatusSummaryAcceptanceSpacePairingIsConfirmed(t *testing.T) {
	h := newTestHub(t)
	ctx := context.Background()
	key := "sha256:0000000000000000000000000000000000000000000000000000000000000001"
	installed, err := h.store.InstallSpaceContact(ctx, peer.SpaceInstall{
		Contact: peer.Contact{IdentityKey: key, Name: "Peer", EstablishedAt: time.Now(), Invited: true},
		Space:   "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ConnectID: [16]byte{1},
		PairingID: sha256.Sum256([]byte("space pairing")), Role: "inviter",
	})
	messageWorkerOK(t, err)
	confirmed, err := h.store.PeerMessages().Confirmed(ctx, key)
	messageWorkerOK(t, err)
	messageSyncEqual(t, confirmed, true)
	snapshot, err := h.pairingSnapshot(ctx)
	messageWorkerOK(t, err)
	messageSyncEqual(t, len(snapshot.Contacts), 1)
	messageSyncEqual(t, snapshot.Contacts[0].Confirmed, true)
	retired, err := h.store.RetireSpaceContact(ctx, key, installed.Epoch, time.Now())
	messageWorkerOK(t, err)
	messageSyncEqual(t, retired, true)
	snapshot, err = h.pairingSnapshot(ctx)
	messageWorkerOK(t, err)
	messageSyncEqual(t, len(snapshot.Contacts), 1)
	messageSyncEqual(t, snapshot.Contacts[0].Confirmed, false)
	if snapshot.Contacts[0].UnpairedAt == nil {
		t.Fatal("retired contact must be marked unpaired")
	}
}
