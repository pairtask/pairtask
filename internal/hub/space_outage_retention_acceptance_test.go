package hub

import (
	"context"
	"crypto"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
)

func TestSpaceManagedPairingSurvivesDirectoryOutage(t *testing.T) {
	f := newSpaceOutageFixture(t)
	f.directory.fail[f.mapBefore.Space] = errors.New("lookup pairbook.example: no such host")
	if err := f.hub.RefreshSpace(f.ctx, f.mapBefore.Space); err == nil {
		t.Fatal("expected the directory lookup to fail")
	}
	f.now = time.UnixMilli(f.mapBefore.ExpiresAt)
	f.lapse()
	if f.hub.grants(f.mapBefore.Space, f.self, f.target) {
		t.Fatal("a lapsed map must not authorize a new pairing")
	}
	f.reconcile(t, f.hub, f.epoch)

	// The retained association survives a restart even though the map is
	// still expired and the directory has not answered.
	reopened := New(f.hub.store, 0, slog.Default())
	t.Cleanup(reopened.authority.close)
	reopened.SetSpaceTiming(f.timing())
	reopened.restoreSpaceMaps(f.ctx)
	f.reconcile(t, reopened, f.epoch)

	// A renewed map grants the same connection at the same pairing epoch.
	delete(f.directory.fail, f.mapBefore.Space)
	f.refresh(t, true)
	if !f.hub.grants(f.mapBefore.Space, f.self, f.target) {
		t.Fatal("renewed map did not restore the grant")
	}
	f.reconcile(t, f.hub, f.epoch)
}

func TestSpaceManagedPairingRetiresOnWithdrawalOrLeave(t *testing.T) {
	t.Run("newer verified map withdraws grant", func(t *testing.T) {
		f := newSpaceOutageFixture(t)
		f.refresh(t, false)
		f.reconcile(t, f.hub, 0)
	})
	t.Run("local workspace leaves space", func(t *testing.T) {
		f := newSpaceOutageFixture(t)
		messageWorkerOK(t, f.hub.unpinSpace(f.ctx, spaceKey(f.mapBefore.Space)))
		f.reconcile(t, f.hub, 0)
	})
}

type spaceOutageFixture struct {
	ctx          context.Context
	hub          *Hub
	directory    *refusingMapDirectory
	mapBefore    pairbook.SignedSpaceMap
	self, target string
	epoch        int64
	now          time.Time
	lapse        func()
}

func newSpaceOutageFixture(t *testing.T) *spaceOutageFixture {
	t.Helper()
	initial, self, target := retireGrantFixture()
	f := &spaceOutageFixture{
		ctx: context.Background(), hub: newTestHub(t), mapBefore: initial, self: self, target: target,
		now:       time.UnixMilli(initial.IssuedAt),
		directory: &refusingMapDirectory{maps: map[string]pairbook.SignedSpaceMap{initial.Space: initial}, fail: map[string]error{}},
	}
	t.Cleanup(f.hub.authority.close)
	if problem := f.hub.loadIdentity(f.ctx); problem != "" {
		t.Fatal(problem)
	}
	f.hub.SetSpaceTiming(f.timing())
	f.hub.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) { return f.directory, nil }})
	pin := space.Pin{Space: initial.Space, Owner: pairbook.KeyID(initial.Owner), Base: hubDirectory, JoinedAt: f.now}
	messageWorkerOK(t, f.hub.store.PinSpace(f.ctx, pin))
	f.epoch = retirementCandidate(t, f.hub, f.self, f.target)
	messageWorkerOK(t, f.hub.RefreshSpace(f.ctx, pin.Space))
	if !f.hub.grants(pin.Space, f.self, f.target) {
		t.Fatal("fixture did not grant the pairing")
	}
	return f
}

func (f *spaceOutageFixture) timing() SpaceTiming {
	return SpaceTiming{
		Now: func() time.Time { return f.now },
		After: func(_ time.Duration, expire func()) func() bool {
			f.lapse = expire
			return func() bool { return true }
		},
	}
}

func (f *spaceOutageFixture) refresh(t *testing.T, keepGrant bool) {
	t.Helper()
	next := f.mapBefore.SpaceMap
	next.Version++
	next.IssuedAt = f.now.UnixMilli()
	next.ExpiresAt = f.now.Add(time.Hour).UnixMilli()
	if !keepGrant {
		next.Grants = nil
	}
	f.directory.maps[next.Space] = pairbook.SignSpaceMap(hubSpaceKey("retire owner"), next)
	messageWorkerOK(t, f.hub.RefreshSpace(f.ctx, next.Space))
}

func (f *spaceOutageFixture) reconcile(t *testing.T, h *Hub, wantEpoch int64) {
	t.Helper()
	messageWorkerOK(t, h.retireUngranted(f.ctx, f.self))
	managed, err := h.store.ManagedSpaceContacts(f.ctx)
	messageWorkerOK(t, err)
	if got := managed[f.target]; got != wantEpoch {
		t.Fatalf("space-managed pairing epoch after reconcile = %d, want %d", got, wantEpoch)
	}
	confirmed, err := h.store.PeerMessages().Confirmed(f.ctx, f.target)
	messageWorkerOK(t, err)
	if confirmed != (wantEpoch != 0) {
		t.Fatalf("space-managed pairing confirmed = %t at wanted epoch %d", confirmed, wantEpoch)
	}
}
