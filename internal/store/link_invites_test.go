package store_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/store"
)

// linkFixture is a store with one invite and joins through it.
type linkFixture struct {
	t    *testing.T
	db   *store.Store
	path string
	id   string
}

func newLinkFixture(t *testing.T, v peer.LinkInvite) *linkFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "links.db")
	f := &linkFixture{t: t, db: pairSQLite(t, path), path: path, id: v.ID}
	pairOK(t, f.db.CreateLinkInvite(context.Background(), v))
	return f
}

func linkInviteOf(kind string, uses int, ttl time.Duration, secret []byte) peer.LinkInvite {
	now := time.Now().UTC()
	return peer.LinkInvite{ID: strings.Repeat("ab", 16), Kind: kind, MaxUses: uses, CreatedAt: now, ExpiresAt: now.Add(ttl), Secret: secret}
}

// join commits a join through the invite by identity n.
func (f *linkFixture) join(n int) (peer.PairingRequest, error) {
	f.t.Helper()
	o := peer.PairingOutcome{OperationID: fmt.Sprintf("%032x", n), InvitationID: peer.AttemptInvitationID(f.id, fmt.Sprintf("%032x", n+500)),
		IdentityKey: "sha256:" + strings.Repeat(fmt.Sprintf("%x", n%16), 64), Name: fmt.Sprintf("Peer %d", n), TranscriptID: bytes.Repeat([]byte{byte(n)}, 64), At: time.Now().UTC()}
	return f.db.Commit(context.Background(), o)
}

func (f *linkFixture) invite() peer.LinkInvite {
	f.t.Helper()
	v, err := f.db.LinkInvite(context.Background(), f.id, time.Now())
	pairOK(f.t, err)
	return v
}

func secret16(b byte) []byte { return bytes.Repeat([]byte{b}, peer.InviteSecretBytes) }

func TestAOnePersonInviteIsUsedAtAcceptAndThenEnds(t *testing.T) {
	f := newLinkFixture(t, linkInviteOf(peer.InviteForOne, 1, time.Hour, secret16(1)))
	first, err := f.join(1)
	pairOK(t, err)
	if _, err := f.join(2); !errors.Is(err, peer.ErrInviteBusy) {
		t.Fatalf("a second join while one waits: %v", err)
	}
	if v := f.invite(); v.Uses != 0 || v.Pending != 1 {
		t.Fatalf("before Accept: %+v", v)
	}
	_, err = f.db.Accept(context.Background(), first.IdentityKey)
	pairOK(t, err)
	v := f.invite()
	if v.Uses != 1 || v.Secret != nil || !errors.Is(v.Refusal(time.Now()), peer.ErrInviteUsedUp) {
		t.Fatalf("after Accept: uses %d, secret kept %v", v.Uses, v.Secret != nil)
	}
	if _, err := f.join(3); !errors.Is(err, peer.ErrInviteUsedUp) {
		t.Fatalf("a join after the only use: %v", err)
	}
}

func TestADeclineIsRecordedAndTheInviteStaysUsable(t *testing.T) {
	f := newLinkFixture(t, linkInviteOf(peer.InviteForOne, 1, time.Hour, secret16(2)))
	first, err := f.join(1)
	pairOK(t, err)
	_, err = f.db.Reject(context.Background(), first.IdentityKey)
	pairOK(t, err)
	n, err := f.db.LinkDeclinesSince(context.Background(), f.id, time.Now().Add(-time.Hour))
	pairOK(t, err)
	pairEqual(t, n, 1)
	if v := f.invite(); v.Uses != 0 || v.Pending != 0 || v.Refusal(time.Now()) != nil {
		t.Fatalf("after a decline: %+v", v)
	}
	if _, err := f.join(2); err != nil {
		t.Fatalf("a new join after a decline: %v", err)
	}
}

func TestWithdrawalDeclinesWaitingRequestsAndRefusesJoins(t *testing.T) {
	f := newLinkFixture(t, linkInviteOf(peer.InviteOpen, 5, 24*time.Hour, secret16(3)))
	a, err := f.join(1)
	pairOK(t, err)
	b, err := f.join(2)
	pairOK(t, err)
	pairOK(t, f.db.WithdrawLinkInvite(context.Background(), f.id, time.Now()))
	for _, r := range []peer.PairingRequest{a, b} {
		got, _, err := f.db.Request(context.Background(), r.IdentityKey)
		pairOK(t, err)
		if got.State != peer.PairingRejected {
			t.Fatalf("a request waiting through a withdrawn invite is %s", got.State)
		}
	}
	if _, err := f.join(3); !errors.Is(err, peer.ErrInviteWithdrawn) {
		t.Fatalf("a join after withdrawal: %v", err)
	}
	list, err := f.db.LinkInvites(context.Background(), time.Now())
	pairOK(t, err)
	if len(list) != 1 || list[0].Secret != nil || list[0].WithdrawnAt.IsZero() {
		t.Fatalf("listing: %+v", list)
	}
}

func TestAcceptIsRefusedOnceTheInviteExpired(t *testing.T) {
	f := newLinkFixture(t, linkInviteOf(peer.InviteOpen, 3, 1500*time.Millisecond, secret16(4)))
	first, err := f.join(1)
	pairOK(t, err)
	time.Sleep(1600 * time.Millisecond)
	if _, err := f.db.Accept(context.Background(), first.IdentityKey); !errors.Is(err, peer.ErrInvitationExpired) {
		t.Fatalf("Accept after expiry: %v", err)
	}
	if v := f.invite(); v.Uses != 0 {
		t.Fatalf("an expired invite gave a use: %+v", v)
	}
}

func TestInvitesSurviveARestartAndAnEndedSecretLeavesTheFile(t *testing.T) {
	canary := []byte("CANARY-SECRET-16")
	f := newLinkFixture(t, linkInviteOf(peer.InviteOpen, 2, time.Hour, canary))
	pairOK(t, f.db.Close())
	again := pairSQLite(t, f.path)
	v, err := again.LinkInvite(context.Background(), f.id, time.Now())
	pairOK(t, err)
	if !bytes.Equal(v.Secret, canary) {
		t.Fatal("the invite's secret didn't survive a restart")
	}
	pairOK(t, again.WithdrawLinkInvite(context.Background(), f.id, time.Now()))
	pairOK(t, again.Close())
	for _, name := range []string{f.path, f.path + "-journal", f.path + "-wal"} {
		raw, err := os.ReadFile(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		pairOK(t, err)
		if bytes.Contains(raw, canary) {
			t.Fatalf("%s still holds a withdrawn invite's secret", filepath.Base(name))
		}
	}
}
