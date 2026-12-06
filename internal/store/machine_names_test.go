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
	st, ctx := machineNameStore(t), context.Background()
	id, first := signedMachineName(1, "siamion-home-sandbox", 1)
	if kept, err := st.KeepMachineName(ctx, id, first); err != nil || kept.Name != first.Name {
		t.Fatalf("first record: %+v, %v", kept.NameRecord, err)
	}
	_, renamed := signedMachineName(1, "home-sandbox", 2)
	if kept, err := st.KeepMachineName(ctx, id, renamed); err != nil || kept.Name != "home-sandbox" {
		t.Fatalf("rename: %+v, %v", kept.NameRecord, err)
	}
	if kept, err := st.KeepMachineName(ctx, id, first); !errors.Is(err, pairbook.ErrNameRollback) || kept.Name != "home-sandbox" {
		t.Fatalf("rollback: %+v, %v", kept.NameRecord, err)
	}
	_, conflict := signedMachineName(1, "other", 2)
	if kept, err := st.KeepMachineName(ctx, id, conflict); !errors.Is(err, pairbook.ErrNameConflict) || kept.Name != "home-sandbox" {
		t.Fatalf("conflict: %+v, %v", kept.NameRecord, err)
	}
	_, forged := signedMachineName(2, "forged", 9)
	forged.Workspace = id
	if kept, _ := st.KeepMachineName(ctx, id, forged); kept.Name != "home-sandbox" {
		t.Fatalf("a record by another key replaced the name: %+v", kept.NameRecord)
	}
	all, err := st.MachineNames(ctx)
	if err != nil || len(all) != 1 || all[id].Name != "home-sandbox" {
		t.Fatalf("listed: %+v, %v", all, err)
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
