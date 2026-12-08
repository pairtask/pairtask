package store_test

import (
	"context"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

// Unpair, block and allow (#507): an unpair ends the direct pairing and
// refuses nothing in spaces; a block refuses the workspace in every space
// until allowed; a pause is its own refusal, which neither becomes.

func blockRequest(t *testing.T, f *operatorContactFixture, id string) store.ContactUnpair {
	t.Helper()
	r := unpairRequest(t, f, id)
	r.Block = true
	return r
}

func allow(t *testing.T, f *operatorContactFixture, id string) bool {
	t.Helper()
	lifted, err := f.db.AllowContact(context.Background(), store.ContactAllow{OperationID: id, Contact: f.contact,
		AuditID: f.audit(t, contactAuditInput{"allow", id}), At: messageAt})
	pairOK(t, err)
	return lifted
}

// pairedFixture is a contact paired at its first epoch.
func pairedFixture(t *testing.T) *operatorContactFixture {
	t.Helper()
	f := installFixture(t)
	f.installedEpoch(t, 101)
	return f
}

// setPaused pauses or resumes the contact.
func setPaused(t *testing.T, f *operatorContactFixture, id string, paused bool) {
	t.Helper()
	_, err := f.db.SetContactPaused(context.Background(), pauseRequest(t, f, id, paused))
	pairOK(t, err)
}

// endPairing applies an unpair or a block and answers its result.
func endPairing(t *testing.T, f *operatorContactFixture, r store.ContactUnpair) store.ContactUnpairResult {
	t.Helper()
	out, _, err := f.db.UnpairContact(context.Background(), r)
	pairOK(t, err)
	return out
}

// blockedKeys are the blocked workspaces, joined, to compare.
func blockedKeys(t *testing.T, f *operatorContactFixture) string {
	t.Helper()
	blocks, err := f.db.SpaceBlocks(context.Background())
	pairOK(t, err)
	keys := []string{}
	for _, b := range blocks {
		keys = append(keys, b.Workspace)
	}
	return strings.Join(keys, ",")
}

// An unpair is a choice to detach (#585): no space connects the workspace
// again until the operator connects through one on purpose. It isn't a
// block.
func TestUnpairDetachesUntilTheOperatorConnects(t *testing.T) {
	f := pairedFixture(t)
	pairEqual(t, endPairing(t, f, unpairRequest(t, f, "unpair-only")).Changed, true)
	checkWorkspaceRefusal(t, f, true)
	pairEqual(t, blockedKeys(t, f), "")
	liftDetach(t, f, true)
	checkWorkspaceRefusal(t, f, false)
}

func TestPauseThenUnpairLeavesNoLingeringPause(t *testing.T) {
	f := pairedFixture(t)
	setPaused(t, f, "pause-first", true)
	checkWorkspaceRefusal(t, f, true)
	pairEqual(t, blockedKeys(t, f), "") // a pause isn't a block
	endPairing(t, f, unpairRequest(t, f, "then-unpair"))
	liftDetach(t, f, true) // the pause became the detach
	checkWorkspaceRefusal(t, f, false)
}

// liftDetach is the operator connecting through a space; lifted says
// whether a detach was there.
func liftDetach(t *testing.T, f *operatorContactFixture, lifted bool) {
	t.Helper()
	got, err := f.db.LiftDetach(context.Background(), f.contact)
	pairOK(t, err)
	pairEqual(t, got, lifted)
}

func TestBlockRefusesUntilAllowed(t *testing.T) {
	f := pairedFixture(t)
	pairEqual(t, endPairing(t, f, blockRequest(t, f, "block-it")).Changed, true) // the pairing ended, as an unpair ends it
	checkWorkspaceRefusal(t, f, true)
	pairEqual(t, blockedKeys(t, f), f.contact)

	pairEqual(t, allow(t, f, "allow-it"), true)
	checkWorkspaceRefusal(t, f, false)
	confirmed, err := f.db.PeerMessages().Confirmed(context.Background(), f.contact)
	pairOK(t, err)
	pairEqual(t, confirmed, false) // allowing pairs nothing

	pairEqual(t, allow(t, f, "allow-it"), true) // a retry answers the first result
	pairEqual(t, allow(t, f, "allow-again"), false)
}

// What stands after each sequence of the operator's changes: refused in
// spaces, and listed as blocked.
func TestRefusalAfterEachSequence(t *testing.T) {
	for _, tc := range []struct {
		name             string
		steps            func(*testing.T, *operatorContactFixture)
		refused, blocked bool
	}{
		{"block of an unpaired contact only refuses", func(t *testing.T, f *operatorContactFixture) {
			endPairing(t, f, unpairRequest(t, f, "unpair-first"))
			pairEqual(t, endPairing(t, f, blockRequest(t, f, "block-later")).Changed, false)
		}, true, true},
		{"pause then block is a block", func(t *testing.T, f *operatorContactFixture) {
			setPaused(t, f, "pause-first", true)
			endPairing(t, f, blockRequest(t, f, "then-block"))
		}, true, true},
		{"pause then block, allowed", func(t *testing.T, f *operatorContactFixture) {
			setPaused(t, f, "pause-first", true)
			endPairing(t, f, blockRequest(t, f, "then-block"))
			pairEqual(t, allow(t, f, "allow-it"), true)
		}, false, false},
		{"allow keeps a pause", func(t *testing.T, f *operatorContactFixture) {
			setPaused(t, f, "pause-only", true)
			pairEqual(t, allow(t, f, "allow-paused"), false)
		}, true, false},
		{"resume after an allow lifts the pause", func(t *testing.T, f *operatorContactFixture) {
			setPaused(t, f, "pause-only", true)
			allow(t, f, "allow-paused")
			setPaused(t, f, "resume", false)
		}, false, false},
		{"a pause from before the split stays a pause", func(t *testing.T, f *operatorContactFixture) {
			setPaused(t, f, "old-pause", true)
			legacyRefusal(t, f)
		}, true, false},
		{"and a resume lifts it", func(t *testing.T, f *operatorContactFixture) {
			setPaused(t, f, "old-pause", true)
			legacyRefusal(t, f)
			setPaused(t, f, "resume", false)
		}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := pairedFixture(t)
			tc.steps(t, f)
			checkWorkspaceRefusal(t, f, tc.refused)
			pairEqual(t, blockedKeys(t, f) != "", tc.blocked)
		})
	}
}

func TestAnUnpairIDCannotBlock(t *testing.T) {
	f := pairedFixture(t)
	endPairing(t, f, unpairRequest(t, f, "one-id"))
	_, _, err := f.db.UnpairContact(context.Background(), blockRequest(t, f, "one-id"))
	pairEqual(t, err, messaging.ErrConflict)
	pairEqual(t, blockedKeys(t, f), "") // the unpair's detach, not a block
}

// A refusal an unpair wrote before #507 is a block after the upgrade: it
// is listed, Allow lifts it, and it stays lifted across a restart.
func TestLegacyUnpairRefusalIsABlockAllowLiftsForGood(t *testing.T) {
	f := pairedFixture(t)
	endPairing(t, f, unpairRequest(t, f, "old-unpair"))
	legacyRefusal(t, f)
	pairEqual(t, blockedKeys(t, f), f.contact)
	pairEqual(t, allow(t, f, "allow-legacy"), true)
	pairOK(t, f.db.Close())
	f.db = pairSQLite(t, f.path)
	checkWorkspaceRefusal(t, f, false)
	pairEqual(t, blockedKeys(t, f), "")
}

// legacyRefusal rewrites the contact's refusal as a broker before #507
// kept it, without a reason and without the column, and opens again.
func legacyRefusal(t *testing.T, f *operatorContactFixture) {
	t.Helper()
	pairOK(t, f.db.Close())
	_, err := f.raw.Exec(`INSERT INTO space_refusals (workspace, at) VALUES (?, ?) ON CONFLICT DO NOTHING`, f.contact, "2026-11-30T10:27:42.438000000Z")
	pairOK(t, err)
	_, err = f.raw.Exec(`ALTER TABLE space_refusals DROP COLUMN reason`)
	pairOK(t, err)
	f.db = pairSQLite(t, f.path)
}
