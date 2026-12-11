package hub

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
	"github.com/pairtask/pairtask/pairbook/owner"
)

type partialGivenFixture struct {
	f           retryFixture
	self, other string
	directory   *centralStatusDirectory
}
type partialGivenDirectory struct {
	space.MapDirectory
	*centralStatusDirectory
}

func newPartialGivenFixture(t *testing.T) partialGivenFixture {
	t.Helper()
	f := newRetryFixture(t)
	ep, err := f.h.PairingEndpoint()
	messageWorkerOK(t, err)
	now := time.Now()
	_, ownerKey, err := ed25519.GenerateKey(rand.Reader)
	messageWorkerOK(t, err)
	anchor, err := owner.NewAnchor(ownerKey, now)
	messageWorkerOK(t, err)
	me, err := owner.New(ownerKey, anchor)
	messageWorkerOK(t, err)
	first, err := owner.NewSpace(me, owner.Genesis{Space: hubSpaceID, Name: "Org"}, now)
	messageWorkerOK(t, err)
	m := first.SpaceMap
	m.Format = pairbook.MapFormatOrg
	_, second, err := ed25519.GenerateKey(rand.Reader)
	messageWorkerOK(t, err)
	for i, key := range []crypto.Signer{ep.Identity, second} {
		id := pairbook.PersonID{byte(i + 1)}
		m.People = append(m.People, pairbook.MapPerson{Kind: pairbook.KindOrg, PersonID: id, Name: []string{"Ada", "Ben"}[i], Role: pairbook.RoleMember})
		m.Bindings = append(m.Bindings, rosterOrgBinding(t, id, key, now))
	}
	all := pairbook.Selector{Kind: pairbook.SelectAll}
	m.Grants = []pairbook.Grant{{A: all, B: all}}
	f.pin.Owner = me.KeyID()
	messageWorkerOK(t, f.h.store.PinSpace(context.Background(), f.pin))
	messageWorkerOK(t, f.h.KeepSpaceMap(context.Background(), hubSpaceID, pairbook.SignSpaceMap(ownerKey, m)))
	d := &centralStatusDirectory{}
	f.h.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) { return partialGivenDirectory{f.d, d}, nil }})
	return partialGivenFixture{f, m.Bindings[0].Workspace(), m.Bindings[1].Workspace(), d}
}
func (f partialGivenFixture) rows(other, self string) []space.PersonStatus {
	peer := space.PersonStatus{Person: "peer", Workspaces: []space.WorkspaceStatus{{Workspace: f.other, GivenName: other}}}
	if self == "" {
		return []space.PersonStatus{peer}
	}
	return []space.PersonStatus{peer, {Person: "self", Workspaces: []space.WorkspaceStatus{{Workspace: f.self, GivenName: self}}}}
}
func (f partialGivenFixture) requireName(t *testing.T, want string) {
	t.Helper()
	names, err := f.f.h.store.GivenNames(context.Background())
	messageWorkerOK(t, err)
	if got := names[f.f.pin.Space][f.other]; got != want {
		t.Fatalf("partial response overwrote verified peer label: %q, want %q", got, want)
	}
}
func (f partialGivenFixture) baseline(t *testing.T) {
	t.Helper()
	f.directory.rows = f.rows("Original peer name", "Self name")
	f.f.h.fetchStatus(context.Background(), f.f.pin, f.directory)
	f.requireName(t, "Original peer name")
	f.directory.rows = f.rows("Partial peer name", "")
}
func TestPartialStatusMissingSelfLeavesOtherVerifiedGivenNamesUnchanged(t *testing.T) {
	f := newPartialGivenFixture(t)
	f.baseline(t)
	f.f.h.fetchStatus(context.Background(), f.f.pin, f.directory)
	f.requireName(t, "Original peer name")
}
func TestPartialOperatorRosterMissingSelfLeavesGivenNamesUnchanged(t *testing.T) {
	f := newPartialGivenFixture(t)
	f.baseline(t)
	ctx := context.Background()
	step, refusal := f.f.h.mapPeople(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpMapPeople, Space: f.f.pin.Space})
	if refusal != nil {
		t.Fatal(refusal)
	}
	_, _ = step.job(ctx, ctx) // refusing partial response is fine; it may not mutate the cache
	f.requireName(t, "Original peer name")
}
