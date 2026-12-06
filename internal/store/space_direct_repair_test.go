package store_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
)

func TestSpaceDirectRepairPinsDecisionAndClearsPriorOwnership(t *testing.T) {
	ctx := context.Background()
	f := installFixture(t)
	space := peer.SpaceInstall{
		Contact: peer.Contact{IdentityKey: f.contact, Invited: true, Name: "Peer", EstablishedAt: messageAt},
		Space:   "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ConnectID: [16]byte{1},
		PairingID: sha256.Sum256([]byte("space-made pairing")), Role: "inviter",
	}
	old, err := f.db.InstallSpaceContact(ctx, space)
	pairOK(t, err)
	pairEqual(t, managedNow(t, f), true)

	repair := f.epochOutcome(t, 101)
	repair.Repair = f.contact
	_, err = f.db.Commit(ctx, repair)
	pairOK(t, err)
	_, err = f.db.AcceptOperation(ctx, f.contact, "unrelated-operation")
	pairEqual(t, errors.Is(err, peer.ErrStaleDecision), true)
	pairEqual(t, f.exchange(t, repair.OperationID).Decision, peer.PairingPending)
	_, err = f.db.AcceptOperation(ctx, f.contact, repair.OperationID)
	pairOK(t, err)
	result, err := f.db.DeliverExchange(ctx, peer.ExchangeDelivery{IdentityKey: f.contact, OperationID: repair.OperationID, Decision: peer.PairingAccepted, At: messageAt})
	pairOK(t, err)
	pairEqual(t, result.Epoch > old.Epoch, true)
	pairEqual(t, managedNow(t, f), false)
	marks, err := f.db.ManagedSpaceContacts(ctx)
	pairOK(t, err)
	pairEqual(t, len(marks), 0)

	// Neither a later space removal nor a replay of the old space
	// install changes the explicitly confirmed direct pairing.
	retired, err := f.db.RetireSpaceContact(ctx, f.contact, old.Epoch, time.Now())
	pairOK(t, err)
	pairEqual(t, retired, false)
	_, err = f.db.InstallSpaceContact(ctx, space)
	pairOK(t, err)
	pairEqual(t, managedNow(t, f), false)
	confirmed, err := f.db.PeerMessages().Confirmed(ctx, f.contact)
	pairOK(t, err)
	pairEqual(t, confirmed, true)
}

func TestShownRepairDecisionReplayCannotDecideRetiredCandidate(t *testing.T) {
	ctx := context.Background()
	f := installFixture(t)
	f.installedEpoch(t, 101)
	repair := f.epochOutcome(t, 102)
	repair.Repair = f.contact
	_, err := f.db.Commit(ctx, repair)
	pairOK(t, err)
	_, err = f.db.AcceptOperation(ctx, f.contact, repair.OperationID)
	pairOK(t, err)
	first := f.exchange(t, repair.OperationID)
	_, err = f.db.AcceptOperation(ctx, f.contact, repair.OperationID)
	pairOK(t, err)
	second := f.exchange(t, repair.OperationID)
	pairEqual(t, second.DecidedAt.Equal(first.DecidedAt), true)
	_, err = f.db.RejectOperation(ctx, f.contact, repair.OperationID)
	pairEqual(t, errors.Is(err, peer.ErrNotPending), true)

	_, _, err = f.db.UnpairContact(ctx, unpairRequest(t, f, "retire-shown-repair"))
	pairOK(t, err)
	_, err = f.db.AcceptOperation(ctx, f.contact, repair.OperationID)
	pairEqual(t, errors.Is(err, peer.ErrStaleDecision), true)
	pairEqual(t, f.exchange(t, repair.OperationID).State, peer.ExchangeRetired)
}
