package hub

import (
	"context"
	"crypto"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
)

type refusingMapDirectory struct {
	space.MapDirectory
	maps map[string]pairbook.SignedSpaceMap
	fail map[string]error
}

func (d refusingMapDirectory) Map(_ context.Context, pin space.Pin) (pairbook.SignedSpaceMap, error) {
	return d.maps[pin.Space], d.fail[pin.Space]
}

func TestSpaceRefusalLifecycleRetiresOnlyLastSpaceGrant(t *testing.T) {
	ctx := context.Background()
	h := newTestHub(t)
	t.Cleanup(h.authority.close)
	if problem := h.loadIdentity(ctx); problem != "" {
		t.Fatal(problem)
	}
	first, self, target := retireGrantFixture()
	secondMap := first.SpaceMap
	secondMap.Space = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	second := pairbook.SignSpaceMap(hubSpaceKey("retire owner"), secondMap)
	dir := &refusingMapDirectory{maps: map[string]pairbook.SignedSpaceMap{first.Space: first, second.Space: second}, fail: map[string]error{}}
	h.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) { return dir, nil }})
	epoch := retirementCandidate(t, h, self, target)
	for _, m := range []pairbook.SignedSpaceMap{first, second} {
		pin := space.Pin{Space: m.Space, Owner: pairbook.KeyID(m.Owner), Base: hubDirectory, JoinedAt: time.Now()}
		messageWorkerOK(t, h.store.PinSpace(ctx, pin))
		messageWorkerOK(t, h.RefreshSpace(ctx, m.Space))
	}
	direct := remoteHubContact(t, h, 22)
	dir.fail[first.Space] = errors.New("temporary outage")
	if h.RefreshSpace(ctx, first.Space) == nil {
		t.Fatal("expected temporary refresh failure")
	}
	_, active := h.SpaceAuthority(first.Space)
	messageSyncEqual(t, active, true)
	dir.fail[first.Space] = &space.Refusal{Status: 403, Code: "forbidden"}
	if h.RefreshSpace(ctx, first.Space) == nil {
		t.Fatal("expected refusal")
	}
	_, active = h.SpaceAuthority(first.Space)
	messageSyncEqual(t, active, false)
	messageSyncEqual(t, h.refusedByDirectory(first.Space), true)
	_, active = h.SpaceAuthority(second.Space)
	messageSyncEqual(t, active, true)
	messageWorkerOK(t, h.retireUngranted(ctx, self))
	managed, err := h.store.ManagedSpaceContacts(ctx)
	messageWorkerOK(t, err)
	messageSyncEqual(t, managed[target], epoch)

	// A new hub reading the same durable state keeps the refused map inactive.
	reopened := New(h.store, 0, slog.Default())
	defer reopened.authority.close()
	reopened.restoreSpaceMaps(ctx)
	_, active = reopened.SpaceAuthority(first.Space)
	messageSyncEqual(t, active, false)
	messageSyncEqual(t, reopened.refusedByDirectory(first.Space), true)
	_, active = reopened.SpaceAuthority(second.Space)
	messageSyncEqual(t, active, true)

	dir.fail[second.Space] = &space.Refusal{Status: 403, Code: "forbidden"}
	if h.RefreshSpace(ctx, second.Space) == nil {
		t.Fatal("expected refusal")
	}
	messageWorkerOK(t, h.retireUngranted(ctx, self))
	confirmed, err := h.store.PeerMessages().Confirmed(ctx, target)
	messageWorkerOK(t, err)
	messageSyncEqual(t, confirmed, false)
	confirmed, err = h.store.PeerMessages().Confirmed(ctx, direct)
	messageWorkerOK(t, err)
	messageSyncEqual(t, confirmed, true)
	// A later verified refresh may restore space authority, but does not
	// resurrect an ended epoch. A reconciler would install a new one.
	delete(dir.fail, first.Space)
	messageWorkerOK(t, h.RefreshSpace(ctx, first.Space))
	_, active = h.SpaceAuthority(first.Space)
	messageSyncEqual(t, active, true)
	messageSyncEqual(t, h.refusedByDirectory(first.Space), false)
	confirmed, err = h.store.PeerMessages().Confirmed(ctx, target)
	messageWorkerOK(t, err)
	messageSyncEqual(t, confirmed, false)
	regrant := spaceInstall{
		contact: peer.Contact{IdentityKey: target, Name: "Peer", Invited: true, EstablishedAt: time.Now()},
		req:     space.ConnectRequest{Space: first.Space, ConnectID: [16]byte{8}}, own: self, role: "inviter",
	}
	assertRegrantInstallsNewEpoch(t, h, regrant, epoch)
}

func assertRegrantInstallsNewEpoch(t *testing.T, h *Hub, in spaceInstall, old int64) {
	t.Helper()
	ctx := context.Background()
	messageWorkerOK(t, h.installGranted(ctx, in))
	managed, err := h.store.ManagedSpaceContacts(ctx)
	messageWorkerOK(t, err)
	messageSyncEqual(t, managed[in.contact.IdentityKey] > old, true)
	confirmed, err := h.store.PeerMessages().Confirmed(ctx, in.contact.IdentityKey)
	messageWorkerOK(t, err)
	messageSyncEqual(t, confirmed, true)
}

func TestSpaceRefusalLifecycleListenersCanRefreshSameSpace(t *testing.T) {
	ctx := context.Background()
	h := newTestHub(t)
	t.Cleanup(h.authority.close)
	if problem := h.loadIdentity(ctx); problem != "" {
		t.Fatal(problem)
	}
	m, _, _ := retireGrantFixture()
	dir := &refusingMapDirectory{maps: map[string]pairbook.SignedSpaceMap{m.Space: m}, fail: map[string]error{}}
	h.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) { return dir, nil }})
	pin := space.Pin{Space: m.Space, Owner: pairbook.KeyID(m.Owner), Base: hubDirectory, JoinedAt: time.Now()}
	messageWorkerOK(t, h.store.PinSpace(ctx, pin))
	messageWorkerOK(t, h.RefreshSpace(ctx, pin.Space))
	dir.fail[pin.Space] = &space.Refusal{Status: 403, Code: "forbidden"}
	called := false
	h.OnSpaceChange(func(id string) {
		called = true
		// Holding the refresh mutex across a callback would deadlock.
		_ = h.RefreshSpace(ctx, id)
	})
	if h.RefreshSpace(ctx, pin.Space) == nil {
		t.Fatal("expected refusal")
	}
	if !called {
		t.Fatal("directory refusal did not notify listeners")
	}
}
