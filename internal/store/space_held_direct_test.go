package store_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/store"
)

func testSpacePairing(f *operatorContactFixture, index byte) peer.SpaceInstall {
	return peer.SpaceInstall{
		Contact: peer.Contact{IdentityKey: f.contact, Name: "Workspace", EstablishedAt: messageAt, Invited: true},
		Space:   "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ConnectID: [16]byte{index},
		PairingID: sha256.Sum256([]byte{index}), Role: "inviter",
	}
}

func TestSpaceCannotTakeOverLocallyHeldDirectPairing(t *testing.T) {
	ctx := context.Background()
	f := installFixture(t)
	direct := f.installedEpoch(t, 101)
	// A local test fixture represents a direct link the other side ended.
	_, err := f.raw.Exec("UPDATE peer_contacts SET peer_state='unpaired' WHERE identity_key=?", f.contact)
	pairOK(t, err)
	in := testSpacePairing(f, 1)
	_, err = f.db.InstallSpaceContact(ctx, in)
	pairEqual(t, errors.Is(err, store.ErrDirectPairingHeld), true)
	in.Role = "joiner"
	_, err = f.db.InstallSpaceDial(ctx, in, true)
	pairEqual(t, errors.Is(err, store.ErrDirectPairingHeld), true)
	pairEqual(t, f.exchange(t, direct.OperationID).State, peer.ExchangeInstalled)
	pairEqual(t, managedNow(t, f), false)

	// Only the local operator's explicit decision to end its direct link,
	// then to connect through the still-shared space (#585), lets it
	// create a fresh, space-owned link.
	_, _, err = f.db.UnpairContact(ctx, unpairRequest(t, f, "explicit-local-end"))
	pairOK(t, err)
	in = testSpacePairing(f, 2)
	_, err = f.db.InstallSpaceContact(ctx, in)
	pairEqual(t, errors.Is(err, store.ErrSpaceRefused), true) // detached: no space takes it back on its own
	_, err = f.db.LiftDetach(ctx, f.contact)
	pairOK(t, err)
	installed, err := f.db.InstallSpaceContact(ctx, in)
	pairOK(t, err)
	pairEqual(t, installed.Epoch > 1, true)
	pairEqual(t, managedNow(t, f), true)
}

func TestSpaceMayReplacePeerEndedSpaceManagedPairing(t *testing.T) {
	ctx := context.Background()
	f := installFixture(t)
	old, err := f.db.InstallSpaceContact(ctx, testSpacePairing(f, 1))
	pairOK(t, err)
	_, err = f.raw.Exec("UPDATE peer_contacts SET peer_state='unpaired' WHERE identity_key=?", f.contact)
	pairOK(t, err)
	next, err := f.db.InstallSpaceContact(ctx, testSpacePairing(f, 2))
	pairOK(t, err)
	pairEqual(t, next.Epoch > old.Epoch, true)
	pairEqual(t, managedNow(t, f), true)
}
