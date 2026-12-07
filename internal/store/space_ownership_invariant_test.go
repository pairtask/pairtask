package store_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
)

func TestSpaceOwnershipInvariantLiveDirectPairingSurvivesSpaceInstallAndRetirement(t *testing.T) {
	ctx := context.Background()
	f := installFixture(t)
	direct := f.installedEpoch(t, 101)
	in := peer.SpaceInstall{
		Contact: peer.Contact{IdentityKey: f.contact, Name: "Workspace", EstablishedAt: messageAt, Invited: true},
		Space:   "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ConnectID: [16]byte{1},
		PairingID: sha256.Sum256([]byte("Space contact")), Role: "inviter",
	}
	_, err := f.db.InstallSpaceContact(ctx, in)
	pairEqual(t, errors.Is(err, peer.ErrSpaceConflict), true)
	in.Role = "joiner"
	_, err = f.db.InstallSpaceDial(ctx, in, true)
	pairEqual(t, errors.Is(err, peer.ErrSpaceConflict), true)
	pairEqual(t, managedNow(t, f), false)
	retired, err := f.db.RetireSpaceContact(ctx, f.contact, 1, time.Now())
	pairOK(t, err)
	pairEqual(t, retired, false)
	pairEqual(t, f.exchange(t, direct.OperationID).State, peer.ExchangeInstalled)
	confirmed, err := f.db.PeerMessages().Confirmed(ctx, f.contact)
	pairOK(t, err)
	pairEqual(t, confirmed, true)
}

func TestSpaceOwnershipInvariantCodeAddressMoveDoesNotPromoteSpacePairing(t *testing.T) {
	ctx := context.Background()
	f := installFixture(t)
	in := peer.SpaceInstall{
		Contact: peer.Contact{IdentityKey: f.contact, Name: "Workspace", EstablishedAt: messageAt, Invited: true},
		Space:   "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ConnectID: [16]byte{1},
		PairingID: sha256.Sum256([]byte("Space contact")), Role: "inviter",
	}
	installed, err := f.db.InstallSpaceContact(ctx, in)
	pairOK(t, err)
	code := f.epochOutcome(t, 101)
	_, err = f.db.Commit(ctx, code)
	pairOK(t, err)
	pairEqual(t, f.exchange(t, code.OperationID).Kind, peer.KindAddressMove)
	pairEqual(t, managedNow(t, f), true)
	retired, err := f.db.RetireSpaceContact(ctx, f.contact, installed.Epoch, time.Now())
	pairOK(t, err)
	pairEqual(t, retired, true)
	confirmed, err := f.db.PeerMessages().Confirmed(ctx, f.contact)
	pairOK(t, err)
	pairEqual(t, confirmed, false)
}
