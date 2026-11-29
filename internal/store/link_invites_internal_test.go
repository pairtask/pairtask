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
	r, err := tryLinkJoin(s, invite, n)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func tryLinkJoin(s *Store, invite string, n int) (peer.PairingRequest, error) {
	o := peer.PairingOutcome{OperationID: fmt.Sprintf("%032x", n), InvitationID: peer.AttemptInvitationID(invite, fmt.Sprintf("%032x", n+500)),
		IdentityKey: "sha256:" + strings.Repeat("c", 64), Name: "Ann", TranscriptID: bytes.Repeat([]byte{byte(n)}, 64), At: time.Now().UTC()}
	return s.Commit(context.Background(), o)
}

// listedOp is the operation the request is listed with.
func listedOp(t *testing.T, s *Store, identity string) string {
	t.Helper()
	links, err := s.RequestLinks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return links[identity].OperationID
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
	if _, err := s.AcceptOperation(context.Background(), request.IdentityKey, fmt.Sprintf("%032x", 1)); err != nil {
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
	if _, err := s.AcceptOperation(context.Background(), request.IdentityKey, fmt.Sprintf("%032x", 1)); !errors.Is(err, peer.ErrLinkRequestExpired) {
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

func TestADecisionMustNameTheListedOperation(t *testing.T) {
	s, a, b := linkStore(t)
	shown := linkJoin(t, s, a, 1)
	links, err := s.RequestLinks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	op := links[shown.IdentityKey].OperationID
	if links[shown.IdentityKey] != (RequestLink{OperationID: fmt.Sprintf("%032x", 1), InviteID: a}) {
		t.Fatalf("listed: %+v", links)
	}
	// A decision without the listed operation, or with another, changes nothing.
	for _, wrong := range []string{"", fmt.Sprintf("%032x", 42)} {
		if _, err := s.AcceptOperation(context.Background(), shown.IdentityKey, wrong); !errors.Is(err, peer.ErrStaleDecision) {
			t.Fatalf("accept with %q: %v", wrong, err)
		}
	}
	if uses(t, s, a) != 0 {
		t.Fatal("a refused decision took a use")
	}
	// As listed, it is decided and takes the use.
	if _, err := s.AcceptOperation(context.Background(), shown.IdentityKey, op); err != nil {
		t.Fatal(err)
	}
	if got := [2]int{uses(t, s, a), uses(t, s, b)}; got != [2]int{1, 0} {
		t.Fatalf("uses %v: the listed request's invite didn't take the use", got)
	}
}

// codeRequest commits a pairing through a code, not an invite.
func codeRequest(t *testing.T, s *Store) peer.PairingRequest {
	t.Helper()
	o := peer.PairingOutcome{OperationID: fmt.Sprintf("%032x", 7), InvitationID: fmt.Sprintf("%032x", 700),
		IdentityKey: "sha256:" + strings.Repeat("d", 64), Name: "Bob", TranscriptID: bytes.Repeat([]byte{7}, 64), At: time.Now().UTC()}
	r, err := s.Commit(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestANamedOperationOnACodeRequestChangesNothing(t *testing.T) {
	s, _, _ := linkStore(t)
	r := codeRequest(t, s)
	stray := fmt.Sprintf("%032x", 1)
	if _, err := s.AcceptOperation(context.Background(), r.IdentityKey, stray); !errors.Is(err, peer.ErrStaleDecision) {
		t.Fatalf("accept naming an operation the code request doesn't wait on: %v", err)
	}
	if _, err := s.RejectOperation(context.Background(), r.IdentityKey, stray); !errors.Is(err, peer.ErrStaleDecision) {
		t.Fatalf("reject naming it: %v", err)
	}
	got, _, err := s.Request(context.Background(), r.IdentityKey)
	if err != nil || got.State != peer.PairingPending {
		t.Fatalf("after refused decisions: %v %v", got.State, err)
	}
	if _, err := s.AcceptOperation(context.Background(), r.IdentityKey, ""); err != nil {
		t.Fatalf("a code request decided without an operation: %v", err)
	}
}

func TestAnExactReplayOfARecordedDecisionStaysIdempotent(t *testing.T) {
	s, a, _ := linkStore(t)
	r := linkJoin(t, s, a, 1)
	op := listedOp(t, s, r.IdentityKey)
	for range 2 {
		if _, err := s.AcceptOperation(context.Background(), r.IdentityKey, op); err != nil {
			t.Fatalf("accept as listed, again: %v", err)
		}
	}
	if uses(t, s, a) != 1 {
		t.Fatalf("a replayed Accept took %d uses", uses(t, s, a))
	}
}
