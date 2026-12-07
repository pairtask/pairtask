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
	h.SetPairingName("siamion-home-sandbox")
	first := requireOwnName(t, h, "siamion-home-sandbox", 1)
	if err := first.Verify(h.identity.Fingerprint()); err != nil {
		t.Fatalf("own record doesn't verify: %v", err)
	}
	again := requireOwnName(t, h, "siamion-home-sandbox", 1)
	if string(again.Sig) != string(first.Sig) {
		t.Fatal("an unchanged name was signed again")
	}
	h.SetPairingName("home-sandbox")
	requireOwnName(t, h, "home-sandbox", 2)
	if got := h.machineNames(ctx)[h.identity.Fingerprint()]; got != "home-sandbox" {
		t.Fatalf("listed name %q", got)
	}
}

// requireOwnName is h's own record, which must carry name at seq.
func requireOwnName(t *testing.T, h *Hub, name string, seq uint64) pairbook.SignedName {
	t.Helper()
	r, err := h.ownName(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != name {
		t.Fatalf("own name %q, want %q", r.Name, name)
	}
	if r.Seq != seq {
		t.Fatalf("own seq %d, want %d", r.Seq, seq)
	}
	return r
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
	h := newTestHub(t)
	withOwnIdentity(t, h)
	for round, name := range []string{"home-sandbox", "siamion-home-sandbox"} {
		h.SetPairingName(name)
		requireOneSeq(t, concurrentOwnNames(h, 16), uint64(round+1))
		requireOwnWire(t, h, name)
	}
}

// concurrentOwnNames asks h for its record n times at once.
func concurrentOwnNames(h *Hub, n int) []ownNameRead {
	reads := make([]ownNameRead, n)
	var wg sync.WaitGroup
	for i := range reads {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := h.ownName(context.Background())
			reads[i] = ownNameRead{r.Seq, err}
		}()
	}
	wg.Wait()
	return reads
}

type ownNameRead struct {
	seq uint64
	err error
}

// requireOneSeq: every read succeeded and saw seq.
func requireOneSeq(t *testing.T, reads []ownNameRead, seq uint64) {
	t.Helper()
	for _, r := range reads {
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.seq != seq {
			t.Fatalf("a reader saw seq %d, want %d", r.seq, seq)
		}
	}
}

// requireOwnWire: h has a record to send, and keeps name as its own.
func requireOwnWire(t *testing.T, h *Hub, name string) {
	t.Helper()
	ctx := context.Background()
	if h.ownNameWire(ctx) == nil {
		t.Fatal("no record to send")
	}
	if got := h.machineNames(ctx)[h.identity.Fingerprint()]; got != name {
		t.Fatalf("kept %q, want %q", got, name)
	}
}

// withOwnIdentity gives h a workspace identity, published as the running
// hub publishes it once loaded.
func withOwnIdentity(t *testing.T, h *Hub) {
	t.Helper()
	h.identity = addressPeer(t)
	h.pair.endpoint.Store(&PairingEndpoint{Identity: h.identity})
}
