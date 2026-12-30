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
// lets the space make it again (#638), after what the operator did between.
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
	f.join(t)
	f.install(t, 1)
	remoteHubClient(t, h, "builder", protocol.Version)
	remoteHubClient(t, h, "tester", protocol.Version)
	remoteHubShare(t, h, target, "builder", "tester")
	return f
}

// join pins the space and reads its map.
func (f remadeFixture) join(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	messageWorkerOK(t, f.h.store.PinSpace(ctx, space.Pin{Space: f.m.Space, Owner: pairbook.KeyID(f.m.Owner), Base: hubDirectory, JoinedAt: time.Now()}))
	messageWorkerOK(t, f.h.RefreshSpace(ctx, f.m.Space))
}

// rejoin leaves the space and joins it again, both the operator's steps.
func (f remadeFixture) rejoin(t *testing.T) {
	t.Helper()
	messageWorkerOK(t, f.h.store.UnpinSpace(context.Background(), f.m.Space))
	f.join(t)
}

func (f remadeFixture) shared(t *testing.T) []string {
	t.Helper()
	shared, err := f.h.store.PeerMessages().SharedAgents(context.Background(), f.target)
	messageWorkerOK(t, err)
	return shared
}

func (f remadeFixture) remake(t *testing.T, between ...func(*testing.T)) {
	t.Helper()
	ctx := context.Background()
	f.dir.fail[f.m.Space] = &space.Refusal{Status: 403, Code: "forbidden"}
	if f.h.RefreshSpace(ctx, f.m.Space) == nil {
		t.Fatal("expected a refusal")
	}
	messageWorkerOK(t, f.h.retireUngranted(ctx, f.self))
	delete(f.dir.fail, f.m.Space)
	messageWorkerOK(t, f.h.RefreshSpace(ctx, f.m.Space))
	for _, step := range between {
		step(t)
	}
	f.install(t, 8)
}

// install pairs the two through the space, as connect attempt id.
func (f remadeFixture) install(t *testing.T, id byte) {
	t.Helper()
	messageWorkerOK(t, f.h.installGranted(context.Background(), spaceInstall{
		contact: peer.Contact{IdentityKey: f.target, Name: "Peer", Invited: true, EstablishedAt: time.Now()},
		req:     space.ConnectRequest{Space: f.m.Space, ConnectID: [16]byte{id}}, own: f.self, role: "inviter"}))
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

// When a space ends a pairing and makes it again for the same machine and
// person, the same agents are shared again, and nothing is left to offer.
func TestARemadePairingSharesTheSameAgentsAgain(t *testing.T) {
	f := newRemadeFixture(t)
	before := time.Now().Add(-time.Second)
	f.remake(t)
	if shared := f.shared(t); !slices.Equal(shared, []string{"builder", "tester"}) {
		t.Fatalf("shared again: %v", shared)
	}
	v := f.view(t)
	if v.MadeAt == nil || v.MadeAt.Before(before) {
		t.Fatalf("made again at %v", v.MadeAt)
	}
	if len(v.SharedBefore) != 0 {
		t.Fatalf("offered to share again what is shared: %v", v.SharedBefore)
	}
}

// An agent the operator had unshared stays unshared.
func TestAnUnsharedAgentStaysUnsharedOverARemadePairing(t *testing.T) {
	f := newRemadeFixture(t)
	_, err := f.h.store.PeerMessages().Unshare(context.Background(), f.target, []string{"tester"}, time.Now())
	messageWorkerOK(t, err)
	f.remake(t)
	if shared := f.shared(t); !slices.Equal(shared, []string{"builder"}) {
		t.Fatalf("shared again: %v", shared)
	}
}

// Leaving the space is the operator's own step: joining it again shares
// nothing, and the listing says when and what was shared before. What the
// operator shares again leaves the list; the rest stays offered.
func TestRejoiningASpaceSharesNothingAndOffersWhatWasShared(t *testing.T) {
	f := newRemadeFixture(t)
	f.remake(t, f.rejoin)
	if shared := f.shared(t); len(shared) != 0 {
		t.Fatalf("shares came back after the operator left the space: %v", shared)
	}
	for _, want := range [][]string{{"builder", "tester"}, {"tester"}, nil} {
		v := f.view(t)
		if v.MadeAt == nil || !slices.Equal(v.SharedBefore, want) {
			t.Fatalf("made again at %v, shared before %v, want %v", v.MadeAt, v.SharedBefore, want)
		}
		if len(want) > 0 {
			remoteHubShare(t, f.h, f.target, want[0])
		}
	}
}
