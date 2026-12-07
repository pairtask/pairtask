package store

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/pairtask/pairtask/pairbook"
)

// A record the checks turn down never fails the session: a forged one, a
// rollback, and a Seq past what the store keeps exactly.
func TestPeerNameRecordRefusalsAreNotSessionErrors(t *testing.T) {
	st, ctx := machineNameStore(t), context.Background()
	p := st.PeerMessages()
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{9}, ed25519.SeedSize))
	id := pairbook.KeyID(priv.Public().(ed25519.PublicKey))
	sign := func(name string, seq uint64) []byte {
		return pairbook.SignName(priv, pairbook.NameRecord{Workspace: id, Name: name, Seq: seq, At: 1}).Wire()
	}
	if changed, err := p.SetPeerNameRecord(ctx, id, sign("work-mac", 1<<63), time.Now()); err != nil || changed {
		t.Fatalf("an unstorable seq: changed %v, %v", changed, err)
	}
	if changed, err := p.SetPeerNameRecord(ctx, id, sign("work-mac", 2), time.Now()); err != nil || !changed {
		t.Fatalf("first record: changed %v, %v", changed, err)
	}
	if changed, err := p.SetPeerNameRecord(ctx, id, sign("old", 1), time.Now()); err != nil || changed {
		t.Fatalf("rollback: changed %v, %v", changed, err)
	}
	if changed, err := p.SetPeerNameRecord(ctx, id, sign("other", 2), time.Now()); err != nil || changed {
		t.Fatalf("conflict: changed %v, %v", changed, err)
	}
	if changed, err := p.SetPeerNameRecord(ctx, "sha256:"+string(bytes.Repeat([]byte("a"), 64)), sign("forged", 3), time.Now()); err != nil || changed {
		t.Fatalf("forged: changed %v, %v", changed, err)
	}
	if changed, err := p.SetPeerNameRecord(ctx, id, []byte{1, 2, 3}, time.Now()); err != nil || changed {
		t.Fatalf("garbage: changed %v, %v", changed, err)
	}
}

// A store that can't write is a session error, kept record or not.
func TestPeerNameRecordStoreFailureIsAnError(t *testing.T) {
	st, ctx := machineNameStore(t), context.Background()
	p := st.PeerMessages()
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{10}, ed25519.SeedSize))
	id := pairbook.KeyID(priv.Public().(ed25519.PublicKey))
	first := pairbook.SignName(priv, pairbook.NameRecord{Workspace: id, Name: "a", Seq: 1, At: 1}).Wire()
	if _, err := p.SetPeerNameRecord(ctx, id, first, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`DROP TABLE machine_names`); err != nil {
		t.Fatal(err)
	}
	next := pairbook.SignName(priv, pairbook.NameRecord{Workspace: id, Name: "b", Seq: 2, At: 2}).Wire()
	if _, err := p.SetPeerNameRecord(ctx, id, next, time.Now()); err == nil {
		t.Fatal("a store that can't write reported nothing")
	}
}
