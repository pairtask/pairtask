package store

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/pairbook"
)

// A record the checks turn down never fails the session: a forged one, a
// rollback, and a Seq past what the store keeps exactly.
func TestPeerNameRecordRefusalsAreNotSessionErrors(t *testing.T) {
	st := machineNameStore(t)
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{9}, ed25519.SeedSize))
	id := pairbook.KeyID(priv.Public().(ed25519.PublicKey))
	sign := func(name string, seq uint64) []byte {
		return pairbook.SignName(priv, pairbook.NameRecord{Workspace: id, Name: name, Seq: seq, At: 1}).Wire()
	}
	other := "sha256:" + strings.Repeat("a", 64)
	for _, c := range []struct {
		what, contact string
		record        []byte
		changed       bool
	}{
		{"an unstorable seq", id, sign("work-mac", 1<<63), false},
		{"the first record", id, sign("work-mac", 2), true},
		{"a rollback", id, sign("old", 1), false},
		{"a conflict", id, sign("other", 2), false},
		{"a record for another key", other, sign("forged", 3), false},
		{"garbage", id, []byte{1, 2, 3}, false},
	} {
		changed, err := st.PeerMessages().SetPeerNameRecord(context.Background(), c.contact, c.record, time.Now())
		if err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		if changed != c.changed {
			t.Fatalf("%s: changed %v", c.what, changed)
		}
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
