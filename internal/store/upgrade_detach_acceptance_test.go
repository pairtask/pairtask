package store_test

import (
	"context"
	"testing"
)

// Before #585, explicit unpairs created the durable unpair operation and
// tombstone but no refusal. An upgrade must honor existing decisions too.
func TestUpgradePreservesExistingExplicitUnpair(t *testing.T) {
	ctx := context.Background()
	f := pairedFixture(t)
	out := endPairing(t, f, unpairRequest(t, f, "pre-585-unpair"))
	pairEqual(t, out.Changed, true)
	// Reconstruct the prior schema's exact semantics: leave the durable
	// operation result/tombstone intact; older unpair did not write refusal.
	_, err := f.raw.Exec("DELETE FROM space_refusals WHERE workspace = ?", f.contact)
	pairOK(t, err)
	pairOK(t, f.db.Close())
	f.db = pairSQLite(t, f.path)
	refused, err := f.db.SpaceRefused(ctx, f.contact)
	pairOK(t, err)
	pairEqual(t, refused, true)
	// It must be a detach, not a block.
	pairEqual(t, blockedKeys(t, f), "")
	lifted, err := f.db.LiftDetach(ctx, f.contact)
	pairOK(t, err)
	pairEqual(t, lifted, true)
}
