package messaging_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/pairbook"
)

// #557: two directly paired machines give each other their own signed
// names before any message, and each keeps the other's only when it
// verifies against that machine's key.

type namedMachine struct {
	priv ed25519.PrivateKey
	id   string
}

func machine(seed byte) namedMachine {
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
	return namedMachine{priv, pairbook.KeyID(priv.Public().(ed25519.PublicKey))}
}

func (m namedMachine) record(name string, seq uint64) []byte {
	return pairbook.SignName(m.priv, pairbook.NameRecord{Workspace: m.id, Name: name, Seq: seq, At: 1_700_000_000_000}).Wire()
}

// namedSide is a session side that knows its peer as peer.id and tells it
// the record own gives.
func namedSide(t *testing.T, peer namedMachine, own func() []byte) presenceSide {
	t.Helper()
	side := newPresenceSide(t, peer.id, false, messaging.Presence{})
	side.db.SetOwnNameRecord(func(context.Context) []byte { return own() })
	return side
}

func keptName(t *testing.T, side presenceSide, peer namedMachine) string {
	t.Helper()
	r, err := side.db.MachineName(context.Background(), peer.id)
	sessionOK(t, err)
	return r.Name
}

func TestNamesCrossARoundEitherWay(t *testing.T) {
	desk, sandbox := machine(1), machine(2)
	dialer := namedSide(t, sandbox, func() []byte { return desk.record("siamion-home-desktop", 1) })
	server := namedSide(t, desk, func() []byte { return sandbox.record("siamion-home-sandbox", 1) })
	if v, result := exchangeResult(t, dialer, server); v != messaging.RoomMemberVersion || !result.NameChanged {
		t.Fatalf("agreed %d, name changed %v", v, result.NameChanged)
	}
	if got := keptName(t, server, desk); got != "siamion-home-desktop" {
		t.Fatalf("server kept %q for the dialer", got)
	}
	if got := keptName(t, dialer, sandbox); got != "siamion-home-sandbox" {
		t.Fatalf("dialer kept %q for the server", got)
	}
}

// A record signed by another key, and no record at all, change nothing and
// never fail the session.
func TestANameThatDoesNotVerifyChangesNothing(t *testing.T) {
	desk, sandbox, stranger := machine(3), machine(4), machine(5)
	forged := func() []byte {
		r := pairbook.SignName(stranger.priv, pairbook.NameRecord{Workspace: desk.id, Name: "forged", Seq: 9, At: 1})
		return r.Wire()
	}
	dialer := namedSide(t, sandbox, forged)
	server := namedSide(t, desk, func() []byte { return nil })
	if v := exchange(t, dialer, server); v != messaging.RoomMemberVersion {
		t.Fatalf("agreed %d", v)
	}
	if got := keptName(t, server, desk); got != "" {
		t.Fatalf("a forged record named the dialer %q", got)
	}
	if got := keptName(t, dialer, sandbox); got != "" {
		t.Fatalf("an empty record named the server %q", got)
	}
}

// A rename on the next round replaces the name; the old record again
// doesn't roll it back.
func TestARenameReplacesTheNameAndAnOldRecordDoesNot(t *testing.T) {
	desk, sandbox := machine(6), machine(7)
	current := desk.record("work-mac", 1)
	dialer := namedSide(t, sandbox, func() []byte { return current })
	server := namedSide(t, desk, func() []byte { return nil })
	exchange(t, dialer, server)
	current = desk.record("siamion-work-desktop", 2)
	exchange(t, dialer, server)
	if got := keptName(t, server, desk); got != "siamion-work-desktop" {
		t.Fatalf("rename kept %q", got)
	}
	current = desk.record("work-mac", 1)
	exchange(t, dialer, server)
	if got := keptName(t, server, desk); got != "siamion-work-desktop" {
		t.Fatalf("an older record rolled the name back to %q", got)
	}
}
