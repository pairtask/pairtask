package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
)

// linkStore is a store with two invites, A and B.
func linkStore(t *testing.T) (*Store, string, string) {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "links.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	now := time.Now()
	a, b := strings.Repeat("aa", 16), strings.Repeat("bb", 16)
	for i, id := range []string{a, b} {
		v := peer.LinkInvite{ID: id, Kind: peer.InviteOpen, MaxUses: 3, CreatedAt: now, ExpiresAt: now.Add(time.Hour), Secret: bytes.Repeat([]byte{byte(i + 1)}, 16)}
		if err := s.CreateLinkInvite(context.Background(), v); err != nil {
			t.Fatal(err)
		}
	}
	return s, a, b
}

func linkJoin(t *testing.T, s *Store, invite string, n int) peer.PairingRequest {
	t.Helper()
	o := peer.PairingOutcome{OperationID: fmt.Sprintf("%032x", n), InvitationID: peer.AttemptInvitationID(invite, fmt.Sprintf("%032x", n+500)),
		IdentityKey: "sha256:" + strings.Repeat("c", 64), Name: "Ann", TranscriptID: bytes.Repeat([]byte{byte(n)}, 64), At: time.Now().UTC()}
	r, err := s.Commit(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func uses(t *testing.T, s *Store, id string) int {
	t.Helper()
	v, err := s.LinkInvite(context.Background(), id, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return v.Uses
}

func TestADecisionTakesTheUseOfTheRequestsOwnOperation(t *testing.T) {
	s, a, b := linkStore(t)
	request := linkJoin(t, s, a, 1)
	// A newer waiting row for the same identity through B, which the
	// request doesn't wait on: deciding must not touch it.
	if _, err := s.db.Exec(`INSERT INTO link_invite_joins(operation_id, invite_id, identity_key, name, state, at) VALUES(?,?,?,?,?,?)`,
		fmt.Sprintf("%032x", 99), b, request.IdentityKey, "Ann", linkJoinPending, time.Now().Add(time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Accept(context.Background(), request.IdentityKey); err != nil {
		t.Fatal(err)
	}
	if uses(t, s, a) != 1 || uses(t, s, b) != 0 {
		t.Fatalf("A has %d uses and B %d: the decision took another invite's use", uses(t, s, a), uses(t, s, b))
	}
}

func TestAcceptRefusesARequestThatWaitedTooLong(t *testing.T) {
	s, a, _ := linkStore(t)
	request := linkJoin(t, s, a, 1)
	if _, err := s.db.Exec(`UPDATE link_invite_joins SET at = ?`, time.Now().Add(-peer.LinkPendingTTL-time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Accept(context.Background(), request.IdentityKey); !errors.Is(err, peer.ErrLinkRequestExpired) {
		t.Fatalf("Accept of a stale request: %v", err)
	}
	if uses(t, s, a) != 0 {
		t.Fatal("a stale request took a use")
	}
}

func TestSettlingDropsAnExpiredInvitesSecretUnread(t *testing.T) {
	s, a, _ := linkStore(t)
	if _, err := s.db.Exec(`UPDATE link_invites SET expires_at = ? WHERE id = ?`, time.Now().Add(-time.Millisecond).UnixMilli(), a); err != nil {
		t.Fatal(err)
	}
	if err := s.SettleLinkInvites(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	var secret []byte
	if err := s.db.QueryRow(`SELECT secret FROM link_invites WHERE id = ?`, a).Scan(&secret); err != nil {
		t.Fatal(err)
	}
	if secret != nil {
		t.Fatal("an expired invite kept its secret after settling")
	}
}
