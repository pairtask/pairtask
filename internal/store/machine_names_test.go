package store

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"path/filepath"
	"testing"

	"github.com/pairtask/pairtask/pairbook"
)

func machineNameStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "names.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func signedMachineName(seed byte, name string, seq uint64) (string, pairbook.SignedName) {
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
	id := pairbook.KeyID(priv.Public().(ed25519.PublicKey))
	return id, pairbook.SignName(priv, pairbook.NameRecord{Workspace: id, Name: name, Seq: seq, At: 1_700_000_000_000})
}

// A newer record replaces the one kept; an older, a conflicting or a
// forged one never does, and never clears it.
func TestMachineNameKeepsTheNewestVerifiedRecord(t *testing.T) {
	st := machineNameStore(t)
	id, first := signedMachineName(1, "siamion-home-sandbox", 1)
	keep(t, st, offer{id, first, nil, "siamion-home-sandbox"})
	_, renamed := signedMachineName(1, "home-sandbox", 2)
	keep(t, st, offer{id, renamed, nil, "home-sandbox"})
	keep(t, st, offer{id, first, pairbook.ErrNameRollback, "home-sandbox"})
	_, conflict := signedMachineName(1, "other", 2)
	keep(t, st, offer{id, conflict, pairbook.ErrNameConflict, "home-sandbox"})
	_, forged := signedMachineName(2, "forged", 9)
	forged.Workspace = id
	keep(t, st, offer{id, forged, nil, "home-sandbox"})
	all, err := st.MachineNames(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 {
		t.Fatalf("listed %d records", len(all))
	}
	if all[id].Name != "home-sandbox" {
		t.Fatalf("listed %q", all[id].Name)
	}
}

// offer is one record offered for a workspace, the error it must give
// (nil for none), and the name kept afterwards.
type offer struct {
	id     string
	record pairbook.SignedName
	want   error
	name   string
}

// keep makes o's offer and checks its outcome.
func keep(t *testing.T, st *Store, o offer) {
	t.Helper()
	kept, err := st.KeepMachineName(context.Background(), o.id, o.record)
	if !errors.Is(err, o.want) {
		t.Fatalf("offering %q seq %d: error %v, want %v", o.record.Name, o.record.Seq, err, o.want)
	}
	if kept.Name != o.name {
		t.Fatalf("offering %q seq %d kept %q, want %q", o.record.Name, o.record.Seq, kept.Name, o.name)
	}
}

func TestMachineNameReplayIsIdempotent(t *testing.T) {
	st, ctx := machineNameStore(t), context.Background()
	id, r := signedMachineName(3, "work-sandbox", 4)
	for range 2 {
		if kept, err := st.KeepMachineName(ctx, id, r); err != nil || kept.Seq != 4 {
			t.Fatalf("replay: %+v, %v", kept.NameRecord, err)
		}
	}
}

func TestMachineNameUnknownIsZero(t *testing.T) {
	r, err := machineNameStore(t).MachineName(context.Background(), "sha256:none")
	if err != nil || !r.IsZero() {
		t.Fatalf("unknown machine: %+v, %v", r, err)
	}
}
