package hub

import (
	"context"
	"strings"
	"testing"
)

// #557: the machine signs its operator's name once, and again only when
// the name changes, each time with the next Seq.
func TestOwnNameIsSignedOnceAndAgainOnRename(t *testing.T) {
	h, ctx := newTestHub(t), context.Background()
	h.identity = addressPeer(t)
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
	h.identity = addressPeer(t)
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
