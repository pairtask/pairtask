package store_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"slices"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/identity"
	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
	"github.com/pairtask/pairtask/pairbook"
)

func TestStoreRestoresSharesAcrossRestartWithoutOldReviewGrantsOrDirectory(t *testing.T) {
	ctx := t.Context()
	f := newShareRestoreStore(t)
	f.keepMap(t)
	old := f.installSpace(t, 1)
	f.shareWorker(t)
	pairOK(t, f.db.PeerMessages().SetPeerDirectory(ctx, f.contact, []string{"previous-remote-agent"}, messageAt))
	reviews, err := f.db.PeerMessages().SetReviewGrant(ctx, f.contact, store.ReviewGrantChange{
		Agents: []string{"worker"}, Mode: store.ReviewAuto, Publish: true, Now: messageAt,
	})
	pairOK(t, err)
	pairEqual(t, len(reviews), 1)
	f.retireSpace(t, old.Epoch)
	pairOK(t, f.db.Close())
	f.db = pairSQLite(t, f.path)

	next := f.installSpace(t, 2)
	pairEqual(t, next.Epoch, old.Epoch+1)
	f.assertShared(t, "worker")
	assertAgentSnapshot(t, f.operatorContactFixture, store.AgentReachSnapshot{Connected: true})
	reviews, err = f.db.PeerMessages().ReviewGrants(ctx, f.contact)
	pairOK(t, err)
	pairEqual(t, len(reviews), 0)
	pairEqual(t, epochCount(t, f.raw, "SELECT count(*) FROM peer_directory WHERE pairing_epoch=1"), 1)
}

func TestStoreShareRestoreFailureRollsBackPairingAndAllowsRetry(t *testing.T) {
	ctx := t.Context()
	f := newShareRestoreStore(t)
	f.keepMap(t)
	old := f.installSpace(t, 1)
	pairEqual(t, old.Epoch, int64(1))
	f.shareWorker(t)
	f.retireSpace(t, old.Epoch)
	_, err := f.raw.Exec(`CREATE TRIGGER fail_restored_share BEFORE INSERT ON peer_grants
WHEN NEW.pairing_epoch = 2 BEGIN SELECT RAISE(ABORT, 'fixture rejected restored grant'); END`)
	pairOK(t, err)

	if _, err := f.db.InstallSpaceContact(ctx, f.spaceInstall(2)); err == nil {
		t.Fatal("the pairing committed despite the failed grant write")
	}
	confirmed, err := f.db.PeerMessages().Confirmed(ctx, f.contact)
	pairOK(t, err)
	pairEqual(t, confirmed, false)
	pairEqual(t, epochCount(t, f.raw, "SELECT count(*) FROM peer_grants WHERE pairing_epoch=2"), 0)

	_, err = f.raw.Exec("DROP TRIGGER fail_restored_share")
	pairOK(t, err)
	next := f.installSpace(t, 2)
	pairEqual(t, next.Epoch, old.Epoch+1)
	f.assertShared(t, "worker")
}

func TestStoreShareRestoreDoesNotInferWhoAnExistingUnanchoredPairingWasWith(t *testing.T) {
	f := newShareRestoreStore(t)
	// This is the state of a live pairing created before owner evidence
	// was kept. The current map is first read after access was granted.
	old := f.installSpace(t, 1)
	f.shareWorker(t)
	f.keepMap(t)
	f.assertShared(t, "worker")
	f.retireSpace(t, old.Epoch)
	next := f.installSpace(t, 2)
	pairEqual(t, next.Epoch, old.Epoch+1)
	f.assertShared(t)
}

func TestStoreShareRestoreStaysOffAfterAnOperatorDetachesOrBlocks(t *testing.T) {
	for _, action := range []string{"unpair", "block"} {
		t.Run(action, func(t *testing.T) {
			ctx := t.Context()
			f := newShareRestoreStore(t)
			f.keepMap(t)
			old := f.installSpace(t, 1)
			f.shareWorker(t)
			f.retireSpace(t, old.Epoch)

			// The operator's explicit choice comes after the automatic
			// retire, before the next connection.
			request := unpairRequest(t, f.operatorContactFixture, "operator-"+action)
			request.Block = action == "block"
			request.At = time.Now()
			endPairing(t, f.operatorContactFixture, request)
			if request.Block {
				pairEqual(t, allow(t, f.operatorContactFixture, "operator-allow"), true)
			} else {
				c, ok, err := f.db.Contact(ctx, f.contact)
				pairOK(t, err)
				pairEqual(t, ok, true)
				chosen, err := f.db.IntendConnect(ctx, store.Intent{ID: "operator-connect", Workspace: f.contact,
					Space: f.roster.Space, Generation: c.Generation, At: time.Now()})
				pairOK(t, err)
				pairEqual(t, chosen, true)
			}

			next := f.installSpace(t, 2)
			pairEqual(t, next.Epoch, old.Epoch+1)
			f.assertShared(t)
		})
	}
}

func TestStoreShareRestoreDoesNotApplyToPairingByCode(t *testing.T) {
	f := newShareRestoreStore(t)
	f.keepMap(t)
	old := f.installSpace(t, 1)
	f.shareWorker(t)
	f.retireSpace(t, old.Epoch)

	direct := f.installedEpoch(t, 101)
	pairEqual(t, f.exchange(t, direct.OperationID).InstalledEpoch, old.Epoch+1)
	f.assertShared(t)
}

func TestStoreShareRestoreHonorsBlockRecordedByAnOlderBroker(t *testing.T) {
	f := newShareRestoreStore(t)
	f.keepMap(t)
	old := f.installSpace(t, 1)
	f.shareWorker(t)
	f.retireSpace(t, old.Epoch)

	f.withOlderBroker(t, func() {
		endPairing(t, f.operatorContactFixture, blockRequest(t, f.operatorContactFixture, "older-broker-block"))
		pairEqual(t, allow(t, f.operatorContactFixture, "operator-allows-reconnect"), true)
	})
	f.installSpace(t, 2)
	f.assertShared(t)
}

func TestStoreShareRestoreHonorsLeavingAndRejoiningWithAnOlderBroker(t *testing.T) {
	ctx := t.Context()
	f := newShareRestoreStore(t)
	f.keepMap(t)
	old := f.installSpace(t, 1)
	f.shareWorker(t)
	f.retireSpace(t, old.Epoch)
	pin, found, err := f.db.SpacePin(ctx, f.roster.Space)
	pairOK(t, err)
	pairEqual(t, found, true)

	f.withOlderBroker(t, func() {
		pairOK(t, f.db.UnpinSpace(ctx, f.roster.Space))
	})
	pin.JoinedAt = time.Now()
	pairOK(t, f.db.PinSpace(ctx, pin))
	signed := pairbook.SignSpaceMap(f.signingKey, f.roster)
	_, err = f.db.KeepSpaceMap(ctx, f.roster.Space, signed, time.Now())
	pairOK(t, err)
	f.installSpace(t, 2)
	f.assertShared(t)
}

type shareRestoreStore struct {
	*operatorContactFixture
	signingKey ed25519.PrivateKey
	roster     pairbook.SpaceMap
}

func newShareRestoreStore(t *testing.T) *shareRestoreStore {
	t.Helper()
	f := installFixture(t)
	signer, m := mapRecord(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	m.IssuedAt, m.ExpiresAt = now.UnixMilli(), now.Add(time.Hour).UnixMilli()
	workspace, key, err := ed25519.GenerateKey(rand.Reader)
	pairOK(t, err)
	f.contact = pairbook.KeyID(workspace)
	p := m.People[0]
	claim := identity.Claim{Lineage: identity.Lineage(p.Lineage), Epoch: 1, Workspace: f.contact, At: now}.Signed(signer)
	acceptance := identity.Acceptance{Lineage: identity.Lineage(p.Lineage), Epoch: 1,
		Person: pairbook.KeyID(p.Person), Workspace: f.contact, At: now}.Signed(key)
	m.Bindings = []pairbook.Binding{{Claim: claim.Marshal(), Acceptance: acceptance.Marshal(), WorkspaceKey: workspace}}
	return &shareRestoreStore{operatorContactFixture: f, signingKey: signer, roster: m}
}

func (f *shareRestoreStore) keepMap(t *testing.T) {
	t.Helper()
	signed := pairbook.SignSpaceMap(f.signingKey, f.roster)
	pinMap(t, f.db, signed)
	v, err := f.db.KeepSpaceMap(t.Context(), f.roster.Space, signed, time.Now())
	pairOK(t, err)
	_, ok := v.BoundTo(f.contact)
	pairEqual(t, ok, true)
}

func (f *shareRestoreStore) spaceInstall(attempt byte) peer.SpaceInstall {
	in := testSpacePairing(f.operatorContactFixture, attempt)
	in.Space = f.roster.Space
	return in
}

func (f *shareRestoreStore) installSpace(t *testing.T, attempt byte) peer.InstallResult {
	t.Helper()
	installed, err := f.db.InstallSpaceContact(t.Context(), f.spaceInstall(attempt))
	pairOK(t, err)
	pairEqual(t, installed.Changed, true)
	return installed
}

func (f *shareRestoreStore) retireSpace(t *testing.T, epoch int64) {
	t.Helper()
	ok, err := f.db.RetireSpaceContact(t.Context(), f.contact, epoch, time.Now())
	pairOK(t, err)
	pairEqual(t, ok, true)
}

// A broker predating space_pairing_people writes the usual operator
// decisions and leaves the newer table untouched.
func (f *shareRestoreStore) withOlderBroker(t *testing.T, operation func()) {
	t.Helper()
	_, err := f.raw.Exec(`CREATE TRIGGER legacy_broker_keeps_restore_record BEFORE DELETE ON space_pairing_people
BEGIN SELECT RAISE(IGNORE); END`)
	pairOK(t, err)
	defer func() {
		_, err := f.raw.Exec("DROP TRIGGER legacy_broker_keeps_restore_record")
		pairOK(t, err)
	}()
	operation()
}

func (f *shareRestoreStore) shareWorker(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	_, err := f.db.ClaimPendingFor(ctx, protocol.Recipient{AgentID: "worker", SessionID: "worker-session"}, protocol.Version)
	pairOK(t, err)
	_, err = f.db.PeerMessages().Share(ctx, f.contact, []string{"worker"}, messageAt)
	pairOK(t, err)
	f.assertShared(t, "worker")
}

func (f *shareRestoreStore) assertShared(t *testing.T, want ...string) {
	t.Helper()
	agents, err := f.db.PeerMessages().SharedAgents(t.Context(), f.contact)
	pairOK(t, err)
	if !slices.Equal(agents, want) {
		t.Fatalf("shared agents = %v, want %v", agents, want)
	}
}
