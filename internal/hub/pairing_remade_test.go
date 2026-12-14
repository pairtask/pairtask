package hub

import (
	"context"
	"crypto"
	"slices"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
)

// remadeFixture is a hub whose one space made a pairing, with an agent
// shared over it; remake ends that pairing as a refused refresh does and
// lets the space make it again (#638).
type remadeFixture struct {
	h            *Hub
	dir          *refusingMapDirectory
	m            pairbook.SignedSpaceMap
	self, target string
}

func newRemadeFixture(t *testing.T) remadeFixture {
	t.Helper()
	ctx := context.Background()
	h := newTestHub(t)
	t.Cleanup(h.authority.close)
	if problem := h.loadIdentity(ctx); problem != "" {
		t.Fatal(problem)
	}
	m, self, target := retireGrantFixture()
	f := remadeFixture{h: h, m: m, self: self, target: target,
		dir: &refusingMapDirectory{maps: map[string]pairbook.SignedSpaceMap{m.Space: m}, fail: map[string]error{}}}
	h.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) { return f.dir, nil }})
	retirementCandidate(t, h, self, target)
	messageWorkerOK(t, h.store.PinSpace(ctx, space.Pin{Space: m.Space, Owner: pairbook.KeyID(m.Owner), Base: hubDirectory, JoinedAt: time.Now()}))
	messageWorkerOK(t, h.RefreshSpace(ctx, m.Space))
	remoteHubClient(t, h, "builder", protocol.Version)
	remoteHubClient(t, h, "tester", protocol.Version)
	remoteHubShare(t, h, target, "builder", "tester")
	return f
}

func (f remadeFixture) remake(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	f.dir.fail[f.m.Space] = &space.Refusal{Status: 403}
	if f.h.RefreshSpace(ctx, f.m.Space) == nil {
		t.Fatal("expected a refusal")
	}
	messageWorkerOK(t, f.h.retireUngranted(ctx, f.self))
	delete(f.dir.fail, f.m.Space)
	messageWorkerOK(t, f.h.RefreshSpace(ctx, f.m.Space))
	messageWorkerOK(t, f.h.installGranted(ctx, spaceInstall{
		contact: peer.Contact{IdentityKey: f.target, Name: "Peer", Invited: true, EstablishedAt: time.Now()},
		req:     space.ConnectRequest{Space: f.m.Space, ConnectID: [16]byte{8}}, own: f.self, role: "inviter"}))
}

// view is the pairing as the operator's listing shows it.
func (f remadeFixture) view(t *testing.T) protocol.PairingContactView {
	t.Helper()
	ctx := context.Background()
	c, found, err := f.h.store.Contact(ctx, f.target)
	messageWorkerOK(t, err)
	if !found {
		t.Fatal("no contact")
	}
	counts, err := f.h.contactCounts(ctx)
	messageWorkerOK(t, err)
	return f.h.contactView(c, true, counts, f.self)
}

// A first pairing says nothing of having been made again.
func TestAFirstPairingIsNotShownAsMadeAgain(t *testing.T) {
	v := newRemadeFixture(t).view(t)
	if v.MadeAt != nil || len(v.SharedBefore) != 0 {
		t.Fatalf("a first pairing: made %v, shared before %v", v.MadeAt, v.SharedBefore)
	}
}

// When a space ends a pairing and makes it again, nothing is shared, and
// the listing says when it was made again and what was shared before.
func TestARemadePairingSaysSoAndListsWhatWasShared(t *testing.T) {
	f := newRemadeFixture(t)
	before := time.Now().Add(-time.Second)
	f.remake(t)
	shared, err := f.h.store.PeerMessages().SharedAgents(context.Background(), f.target)
	messageWorkerOK(t, err)
	if len(shared) != 0 {
		t.Fatalf("shares were carried to the new pairing: %v", shared)
	}
	v := f.view(t)
	if v.MadeAt == nil || v.MadeAt.Before(before) {
		t.Fatalf("made again at %v", v.MadeAt)
	}
	if !slices.Equal(v.SharedBefore, []string{"builder", "tester"}) {
		t.Fatalf("shared before: %v", v.SharedBefore)
	}
}

// What the operator shares again leaves the list; the rest stays offered.
func TestSharingAgainLeavesOnlyWhatIsStillUnshared(t *testing.T) {
	f := newRemadeFixture(t)
	f.remake(t)
	remoteHubShare(t, f.h, f.target, "builder")
	if v := f.view(t); !slices.Equal(v.SharedBefore, []string{"tester"}) {
		t.Fatalf("shared before, after sharing one again: %v", v.SharedBefore)
	}
	remoteHubShare(t, f.h, f.target, "tester")
	if v := f.view(t); len(v.SharedBefore) != 0 || v.MadeAt == nil {
		t.Fatalf("after sharing all again: %+v", v.SharedBefore)
	}
}
