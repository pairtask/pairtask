package store_test

import (
	"context"
	"crypto/sha256"
	"testing"

	"github.com/pairtask/pairtask/internal/peer"
)

// managedNow: the contact's current pairing is one a space made and manages.
func managedNow(t *testing.T, f *operatorContactFixture) bool {
	t.Helper()
	managed, err := f.db.SpaceManagedNow(context.Background())
	pairOK(t, err)
	return managed[f.contact]
}

// A pairing made by hand is never space-managed; one a space made is,
// until it ends; a pairing by code after it isn't again (desktop#57).
func TestSpaceManagedNowFollowsTheCurrentPairing(t *testing.T) {
	ctx := context.Background()
	f := installFixture(t)
	f.installedEpoch(t, 101) // by code
	pairEqual(t, managedNow(t, f), false)

	endPairingForSpace(t, f, "end-by-hand")
	in := peer.SpaceInstall{Contact: peer.Contact{IdentityKey: f.contact, Name: "Workspace", EstablishedAt: messageAt, Invited: true},
		Space: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ConnectID: [16]byte{1}, PairingID: sha256.Sum256([]byte("a space pairing")), Role: "inviter"}
	_, err := f.db.InstallSpaceContact(ctx, in)
	pairOK(t, err)
	pairEqual(t, managedNow(t, f), true)

	endPairingForSpace(t, f, "end-the-space-one")
	pairEqual(t, managedNow(t, f), false) // ended: nothing is managed now
	f.installedEpoch(t, 102)              // paired by code again
	pairEqual(t, managedNow(t, f), false) // the old mark is for another pairing
}

// endPairingForSpace unpairs the contact, then connects through a space on
// purpose (#585: an unpair detaches until then), so another pairing can
// follow.
func endPairingForSpace(t *testing.T, f *operatorContactFixture, id string) {
	t.Helper()
	_, _, err := f.db.UnpairContact(context.Background(), unpairRequest(t, f, id))
	pairOK(t, err)
	_, err = f.db.LiftDetach(context.Background(), f.contact)
	pairOK(t, err)
}
