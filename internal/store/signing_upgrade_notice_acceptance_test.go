package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

const upgradeNoticeMarker = "pairtask notice: signing-upgrade"

func upgradeNotices(t *testing.T, f *operatorContactFixture) []messaging.Row {
	t.Helper()
	var notices []messaging.Row
	for _, row := range messagePage(t, f.db.PeerMessages(), f.contact) {
		if row.Direction == messaging.DirOut && row.From == "pairtask" {
			notices = append(notices, row)
		}
	}
	return notices
}

func requireUpgradeNoticeCount(t *testing.T, f *operatorContactFixture, want int) []messaging.Row {
	t.Helper()
	got := upgradeNotices(t, f)
	if len(got) != want {
		t.Fatalf("automatic upgrade notices = %d, want %d: %+v", len(got), want, got)
	}
	return got
}

// A pre-v10 peer cannot receive a signed notice. The operator still sees
// the detection locally, including a downgrade after a capable session.
func requireLocalSigningState(t *testing.T, f *operatorContactFixture, want string) {
	t.Helper()
	var version int
	var seen bool
	var recorded string
	pairOK(t, f.raw.QueryRow(`SELECT signing_notice,COALESCE(peer_version,0),EXISTS(SELECT 1 FROM peer_seal_seen WHERE contact=?1) FROM peer_contacts WHERE identity_key=?1`, f.contact).Scan(&recorded, &version, &seen))
	pairEqual(t, recorded, want)
	pairEqual(t, store.ContactSigning(version, seen), want)
	requireUpgradeNoticeCount(t, f, 0)
}

func TestSigningUpgradeNoticeAcceptanceDetectionAcrossRestart(t *testing.T) {
	f := newOperatorContactFixture(t)
	ctx := t.Context()
	bound := pairingVersionBound(t, f)
	pairOK(t, bound.SawVersion(ctx, messaging.PairingVersion))
	requireLocalSigningState(t, f, protocol.ContactSigningUnsupported)
	pairOK(t, f.db.Close())
	f.db = pairSQLite(t, f.path)
	requireLocalSigningState(t, f, protocol.ContactSigningUnsupported)
	pairOK(t, pairingVersionBound(t, f).SawVersion(ctx, messaging.PairingVersion))
	requireLocalSigningState(t, f, protocol.ContactSigningUnsupported)
}

func TestSigningUpgradeNoticeAcceptanceUpgradeThenDowngradeStaysLocal(t *testing.T) {
	f := newOperatorContactFixture(t)
	bound := pairingVersionBound(t, f)
	for _, step := range []struct {
		version byte
		want    string
	}{
		{messaging.PairingVersion, protocol.ContactSigningUnsupported},
		{messaging.SealVersion, ""},
		{messaging.PairingVersion, protocol.ContactSigningDowngraded},
		{messaging.PairingVersion, protocol.ContactSigningDowngraded},
	} {
		pairOK(t, bound.SawVersion(t.Context(), step.version))
		requireLocalSigningState(t, f, step.want)
	}
}

func TestSigningUpgradeNoticeAcceptanceDetectionRetriesAfterRollback(t *testing.T) {
	f := newOperatorContactFixture(t)
	bound := pairingVersionBound(t, f)
	_, err := f.raw.Exec(`CREATE TRIGGER reject_detection AFTER UPDATE OF signing_notice ON peer_contacts BEGIN SELECT RAISE(ABORT, 'test detection failure'); END`)
	pairOK(t, err)
	if err := bound.SawVersion(t.Context(), messaging.PairingVersion); err == nil {
		t.Fatal("failed detection returned success")
	}
	requireLocalSigningState(t, f, "")
	_, err = f.raw.Exec(`DROP TRIGGER reject_detection`)
	pairOK(t, err)
	pairOK(t, bound.SawVersion(t.Context(), messaging.PairingVersion))
	requireLocalSigningState(t, f, protocol.ContactSigningUnsupported)
}

func TestSigningUpgradeNoticeAcceptanceNoNoticeWithoutActiveLegacyPeer(t *testing.T) {
	for _, phase := range []string{"current", "paused", "unpaired", "root"} {
		t.Run(phase, func(t *testing.T) {
			f := newOperatorContactFixture(t)
			ctx := context.Background()
			bound := pairingVersionBound(t, f)
			switch phase {
			case "current":
				pairOK(t, bound.SawVersion(ctx, messaging.SealVersion))
			case "paused":
				_, err := f.raw.Exec(`UPDATE peer_contacts SET paused_at='2026-11-16T00:00:00Z' WHERE identity_key=?`, f.contact)
				pairOK(t, err)
				if err := bound.SawVersion(ctx, messaging.PairingVersion); !errors.Is(err, store.ErrFenced) {
					t.Fatalf("paused session changed signing state: %v", err)
				}
			case "unpaired":
				_, err := f.raw.Exec(`UPDATE peer_contacts SET unpaired_at='2026-11-16T00:00:00Z' WHERE identity_key=?`, f.contact)
				pairOK(t, err)
				if err := bound.SawVersion(ctx, messaging.PairingVersion); !errors.Is(err, store.ErrFenced) {
					t.Fatalf("unpaired session changed signing state: %v", err)
				}
			case "root":
				pairOK(t, f.db.PeerMessages().SawVersion(ctx, messaging.PairingVersion))
			}
			requireUpgradeNoticeCount(t, f, 0)
		})
	}
}

func TestSigningUpgradeNoticeAcceptanceReservedSenderCannotBeClaimedOrAddressed(t *testing.T) {
	if err := protocol.ValidateAgentID("pairtask"); err == nil {
		t.Fatal("a local agent can register as the system-notice sender")
	}
	if messaging.ValidAgent("pairtask") {
		t.Fatal("a peer can address the system-notice sender as an agent")
	}
	f := newOperatorContactFixture(t)
	ctx := context.Background()
	if _, err := f.db.PeerMessages().Share(ctx, f.contact, []string{"pairtask"}, messageAt); err == nil {
		t.Fatal("the system-notice sender can be granted to a contact")
	}
	if _, err := f.db.PeerMessages().Queue(ctx, messaging.Outgoing{Contact: f.contact, ID: "forged-notice",
		From: "pairtask", Text: upgradeNoticeMarker, Now: messageAt}); err == nil {
		t.Fatal("the public queue path can forge a system notice")
	}
	inbound := messageWire("to-system", 1)
	inbound.To = []string{"pairtask"}
	answer, err := f.db.PeerMessages().AcceptVersion(ctx, f.contact,
		messaging.Arrival{Version: int(messaging.RoutingVersion), Message: inbound, At: messageAt})
	pairOK(t, err)
	if answer.Stored {
		t.Fatal("an inbound message addressed to the reserved sender was stored")
	}
	requireUpgradeNoticeCount(t, f, 0)
}
