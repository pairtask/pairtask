package store

import (
	"bytes"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
)

const (
	tailnet = "100.64.0.7:7446"
	lan     = "192.168.1.20:7446"
)

// listeningStore has a valid invite at tailnet, and at lan one expired,
// one withdrawn and one used up.
func listeningStore(t *testing.T) (*Store, string) {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "listening.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	now := time.Now()
	valid := strings.Repeat("a1", 16)
	invites := []peer.LinkInvite{
		{ID: valid, Destination: tailnet, MaxUses: 3, ExpiresAt: now.Add(time.Hour)},
		{ID: strings.Repeat("b2", 16), Destination: lan, MaxUses: 3, ExpiresAt: now.Add(-time.Minute)},
		{ID: strings.Repeat("c3", 16), Destination: lan, MaxUses: 3, ExpiresAt: now.Add(time.Hour)},
		{ID: strings.Repeat("d4", 16), Destination: lan, MaxUses: 1, ExpiresAt: now.Add(time.Hour)},
	}
	for i, v := range invites {
		v.Kind, v.CreatedAt, v.Secret = peer.InviteOpen, now.Add(-2*time.Hour), bytes.Repeat([]byte{byte(i + 1)}, 16)
		mustDo(t, s.CreateLinkInvite(context.Background(), v))
	}
	mustDo(t, s.WithdrawLinkInvite(context.Background(), invites[2].ID, now))
	_, err = s.db.Exec(`UPDATE link_invites SET uses = max_uses WHERE id = ?`, invites[3].ID)
	mustDo(t, err)
	return s, valid
}

func mustDo(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func listeningAt(t *testing.T, s *Store, now time.Time) InviteListening {
	t.Helper()
	l, err := s.InviteListening(context.Background(), now)
	mustDo(t, err)
	return l
}

func TestInviteListeningIsTheValidInvitesAddresses(t *testing.T) {
	s, valid := listeningStore(t)
	l := listeningAt(t, s, time.Now())
	if !slices.Equal(l.Destinations, []string{tailnet}) {
		t.Fatalf("listening at %v, want only the valid invite's address", l.Destinations)
	}
	if !l.Invite(tailnet, valid) {
		t.Fatal("a valid invite is admitted at its address")
	}
	if l.Invite(lan, valid) {
		t.Fatal("an invite is admitted only at its own address")
	}
	if l.Invite(lan, strings.Repeat("c3", 16)) {
		t.Fatal("a withdrawn invite is not admitted")
	}
	if got := listeningAt(t, s, time.Now().Add(2*time.Hour)).Destinations; len(got) != 0 {
		t.Fatalf("still listening at %v after every invite expired", got)
	}
}

func TestInviteListeningKeepsAJoinersSettlementFor15MinutesAfterItsDecisionArrived(t *testing.T) {
	s, valid := listeningStore(t)
	joined := linkJoin(t, s, valid, 7).IdentityKey
	later := time.Now().Add(2 * time.Hour) // the invite has expired
	l := listeningAt(t, s, later)
	if !l.Settles(tailnet, joined) || !slices.Equal(l.Destinations, []string{tailnet}) {
		t.Fatal("a joiner whose decision hasn't reached it must still settle at the invite's address")
	}
	if l.Settles(lan, joined) || l.Settles(tailnet, "sha256:"+strings.Repeat("e", 64)) {
		t.Fatal("only the joiner settles, and only at its invite's address")
	}
	delivered := later.Add(-14 * time.Minute)
	_, err := s.db.Exec(`UPDATE peer_pairing_requests SET delivered_at = ? WHERE identity_key = ?`, stamp(delivered), joined)
	mustDo(t, err)
	if !listeningAt(t, s, later).Settles(tailnet, joined) {
		t.Fatal("within 15 minutes of its decision arriving the joiner still settles")
	}
	if l := listeningAt(t, s, delivered.Add(InviteSettleGrace)); l.Settles(tailnet, joined) || len(l.Destinations) != 0 {
		t.Fatal("15 minutes after its decision arrived the joiner's settlement and the listener end")
	}
}

func TestInviteListeningEndsAnUndecidedSettlementAfter7Days(t *testing.T) {
	s, valid := listeningStore(t)
	joined := linkJoin(t, s, valid, 8).IdentityKey
	if listeningAt(t, s, time.Now().Add(InviteSettleMax+time.Minute)).Settles(tailnet, joined) {
		t.Fatal("a settlement is never kept past 7 days")
	}
}
