package store_test

import (
	"context"
	"testing"
	"time"
)

func TestSpaceHoldCannotFenceADirectPairing(t *testing.T) {
	ctx := context.Background()
	f := installFixture(t)
	f.installedEpoch(t, 101)
	pairEqual(t, managedNow(t, f), false)

	// A previously computed hold may arrive just after a direct repair.
	changed, err := f.db.SetSpaceHold(ctx, f.contact, true, time.Now())
	pairOK(t, err)
	if changed {
		t.Error("the space hold changed a direct pairing")
	}
	_, err = f.db.PeerMessages().Admit(ctx, f.contact)
	if err != nil {
		t.Errorf("the direct pairing could not admit a session: %v", err)
	}
}
