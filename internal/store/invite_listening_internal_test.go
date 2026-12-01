package store

import (
	"bytes"
	"context"
	"fmt"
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
	deliverLinkJoin(t, s, 7, delivered)
	if !listeningAt(t, s, later).Settles(tailnet, joined) {
		t.Fatal("within 15 minutes of its decision arriving the joiner still settles")
	}
	if l := listeningAt(t, s, delivered.Add(InviteSettleGrace)); l.Settles(tailnet, joined) || len(l.Destinations) != 0 {
		t.Fatal("15 minutes after its decision arrived the joiner's settlement and the listener end")
	}
}

// deliverLinkJoin records that join n's decision reached its joiner at.
func deliverLinkJoin(t *testing.T, s *Store, n int, at time.Time) {
	t.Helper()
	res, err := s.db.Exec(`UPDATE pairing_exchanges SET delivered_at = ? WHERE operation_id = ?`, stamp(at), fmt.Sprintf("%032x", n))
	mustDo(t, err)
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatalf("join has %d exchange records", n)
	}
}

// epochLinkJoin is join n through invite as a current machine pairs, an
// exchange that can install; repair names the pairing it replaces.
// epochJoin is join n through invite, repairing a pairing if named.
type epochJoin struct {
	invite string
	n      int
	repair string
}

func epochLinkJoin(t *testing.T, s *Store, j epochJoin) string {
	t.Helper()
	mark, err := s.PairingMark(context.Background())
	mustDo(t, err)
	o := peer.PairingOutcome{OperationID: fmt.Sprintf("%032x", j.n), InvitationID: peer.AttemptInvitationID(j.invite, fmt.Sprintf("%032x", j.n+500)),
		IdentityKey: "sha256:" + strings.Repeat("c", 64), Name: "Ann", TranscriptID: bytes.Repeat([]byte{byte(j.n)}, 64), At: time.Now().UTC(),
		Mode: peer.ModeEpoch, BegunMark: mark, Repair: j.repair}
	r, err := s.Commit(context.Background(), o)
	mustDo(t, err)
	return r.IdentityKey
}

// acceptDelivered accepts join n and has its decision reach the joiner at.
func acceptDelivered(t *testing.T, s *Store, n int, at time.Time) {
	t.Helper()
	machine := "sha256:" + strings.Repeat("c", 64)
	_, err := s.AcceptOperation(context.Background(), machine, fmt.Sprintf("%032x", n))
	mustDo(t, err)
	_, err = s.DeliverExchange(context.Background(), peer.ExchangeDelivery{IdentityKey: machine, OperationID: fmt.Sprintf("%032x", n), Decision: peer.PairingAccepted, At: at})
	mustDo(t, err)
}

// The same machine paired through two invites at two addresses: each
// join's grace is its own, whatever the other's delivery.
func TestInviteListeningKeepsEachJoinsGraceApartForTheSameMachine(t *testing.T) {
	s, first := listeningStore(t)
	second := strings.Repeat("e5", 16)
	now := time.Now()
	mustDo(t, s.CreateLinkInvite(context.Background(), peer.LinkInvite{ID: second, Kind: peer.InviteOpen, Destination: lan, MaxUses: 3,
		CreatedAt: now, ExpiresAt: now.Add(time.Hour), Secret: bytes.Repeat([]byte{9}, 16)}))
	machine := epochLinkJoin(t, s, epochJoin{invite: first, n: 11})
	acceptDelivered(t, s, 11, now.Add(-time.Hour))
	if again := epochLinkJoin(t, s, epochJoin{invite: second, n: 12, repair: machine}); again != machine {
		t.Fatal("the fixture pairs one machine twice")
	}
	later := now.Add(2 * time.Hour) // both invites expired
	l := listeningAt(t, s, later)
	if l.Settles(tailnet, machine) {
		t.Fatal("the first join's grace ended; the later pairing must not reopen it")
	}
	if !l.Settles(lan, machine) {
		t.Fatal("the second join's decision hasn't arrived; the first's delivery must not end it")
	}
	if l := listeningAt(t, s, now.Add(-50*time.Minute)); !l.Settles(tailnet, machine) {
		t.Fatal("the first join settles within 15 minutes of its own delivery, whatever the later pairing")
	}
}

func TestInviteListeningEndsAnUndecidedSettlementAfter7Days(t *testing.T) {
	s, valid := listeningStore(t)
	joined := linkJoin(t, s, valid, 8).IdentityKey
	if listeningAt(t, s, time.Now().Add(InviteSettleMax+time.Minute)).Settles(tailnet, joined) {
		t.Fatal("a settlement is never kept past 7 days")
	}
}
