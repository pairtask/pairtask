package hub

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
)

// #557: the machine signs its operator's name once, and again only when
// the name changes, each time with the next Seq.
func TestOwnNameIsSignedOnceAndAgainOnRename(t *testing.T) {
	h, ctx := newTestHub(t), context.Background()
	withOwnIdentity(t, h)
	self := h.identity.Fingerprint()
	h.SetPairingName("siamion-home-sandbox")
	first, err := h.ownName(ctx)
	if err != nil || first.Name != "siamion-home-sandbox" || first.Seq != 1 {
		t.Fatalf("first record: %+v, %v", first.NameRecord, err)
	}
	if err := first.Verify(self); err != nil {
		t.Fatalf("own record doesn't verify: %v", err)
	}
	again, err := h.ownName(ctx)
	if err != nil || again.Seq != 1 || string(again.Sig) != string(first.Sig) {
		t.Fatalf("an unchanged name was signed again: %+v, %v", again.NameRecord, err)
	}
	h.SetPairingName("home-sandbox")
	renamed, err := h.ownName(ctx)
	if err != nil || renamed.Name != "home-sandbox" || renamed.Seq != 2 {
		t.Fatalf("rename: %+v, %v", renamed.NameRecord, err)
	}
	if got := h.machineNames(ctx)[self]; got != "home-sandbox" {
		t.Fatalf("listed name %q", got)
	}
}

// A machine nobody named has no record, and a name the record can't
// carry keeps the one before.
func TestOwnNameWithoutANameOrWithAnInvalidOne(t *testing.T) {
	h, ctx := newTestHub(t), context.Background()
	withOwnIdentity(t, h)
	if r, err := h.ownName(ctx); err != nil || !r.IsZero() {
		t.Fatalf("an unnamed machine got a record: %+v, %v", r.NameRecord, err)
	}
	h.SetPairingName("work-sandbox")
	if _, err := h.ownName(ctx); err != nil {
		t.Fatal(err)
	}
	h.SetPairingName(strings.Repeat("x", 65))
	if r, err := h.ownName(ctx); err != nil || r.Name != "work-sandbox" {
		t.Fatalf("an over-long name replaced the record: %+v, %v", r.NameRecord, err)
	}
}

// A name a Pairbook passes on is kept only when the machine it is listed
// under signed it; space_members then names that machine.
func TestSpacePeopleCarryVerifiedNamesOnly(t *testing.T) {
	h, ctx := newTestHub(t), context.Background()
	good, bad := addressPeer(t), addressPeer(t)
	record, err := pairbook.SignNameWith(good, pairbook.NameRecord{Workspace: good.Fingerprint(), Name: "ChunFan's Mac", Seq: 1, At: 1})
	if err != nil {
		t.Fatal(err)
	}
	forged := record // listed under another machine's key
	stranger := addressPeer(t)
	outside, err := pairbook.SignNameWith(stranger, pairbook.NameRecord{Workspace: stranger.Fingerprint(), Name: "not in my map", Seq: 1, At: 1})
	if err != nil {
		t.Fatal(err)
	}
	shown := map[string]bool{good.Fingerprint(): true, bad.Fingerprint(): true}
	h.keepNames(ctx, []space.PersonStatus{{Name: "Chun-Fan", Workspaces: []space.WorkspaceStatus{
		{Workspace: good.Fingerprint(), NameRecord: &record},
		{Workspace: bad.Fingerprint(), NameRecord: &forged},
		{Workspace: stranger.Fingerprint(), NameRecord: &outside},
	}}}, shown)
	if _, kept := h.machineNames(ctx)[stranger.Fingerprint()]; kept {
		t.Fatal("a record for a workspace outside the verified map was kept")
	}
	people := h.named(ctx, []protocol.SpacePerson{{Name: "Chun-Fan", Workspaces: []protocol.SpaceWorkspace{
		{Workspace: good.Fingerprint()}, {Workspace: bad.Fingerprint()},
	}}})
	if got := people[0].Workspaces[0].Name; got != "ChunFan's Mac" {
		t.Fatalf("verified name lost: %q", got)
	}
	if got := people[0].Workspaces[1].Name; got != "" {
		t.Fatalf("a record signed by another machine named this one: %q", got)
	}
}

// Heartbeats, peer sessions and roster reads ask for the record at once:
// exactly one record per name, each Seq signed once, and none fails.
func TestOwnNameIsSignedOnceUnderConcurrentReads(t *testing.T) {
	h, ctx := newTestHub(t), context.Background()
	withOwnIdentity(t, h)
	self := h.identity.Fingerprint()
	for round, name := range []string{"home-sandbox", "siamion-home-sandbox"} {
		h.SetPairingName(name)
		var wg sync.WaitGroup
		errs := make(chan error, 16)
		seqs := make(chan uint64, 16)
		for range 16 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r, err := h.ownName(ctx)
				errs <- err
				seqs <- r.Seq
			}()
		}
		wg.Wait()
		close(errs)
		close(seqs)
		for err := range errs {
			if err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
		}
		for seq := range seqs {
			if seq != uint64(round+1) {
				t.Fatalf("round %d: a reader saw seq %d", round, seq)
			}
		}
		if wire := h.ownNameWire(ctx); wire == nil {
			t.Fatalf("round %d: no record to send", round)
		}
		if got := h.machineNames(ctx)[self]; got != name {
			t.Fatalf("round %d: kept %q", round, got)
		}
	}
}

// withOwnIdentity gives h a workspace identity, published as the running
// hub publishes it once loaded.
func withOwnIdentity(t *testing.T, h *Hub) {
	t.Helper()
	h.identity = addressPeer(t)
	h.pair.endpoint.Store(&PairingEndpoint{Identity: h.identity})
}
