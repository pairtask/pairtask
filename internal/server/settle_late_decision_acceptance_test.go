//go:build linux

package server

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/hub"
	"github.com/pairtask/pairtask/internal/peer"
)

// #788. An inviter can decide much later than the first twelve polls.
// Both the decision and the receipt must get through without a restart or
// an operator settle, even if the inviter was asleep in the meantime.
func TestSettleAutomaticLateDecisionAcrossTwoBrokers(t *testing.T) {
	for _, test := range []struct {
		name    string
		delay   time.Duration
		offline bool
	}{
		{"hour-pending", time.Hour, false},
		{"day-pending", 24 * time.Hour, false},
		{"night-offline", 12 * time.Hour, true},
	} {
		for _, decision := range []string{"accept", "reject"} {
			t.Run(test.name+"/"+decision, func(t *testing.T) {
				checkLateSettlement(t, test.delay, test.offline, decision)
			})
		}
	}
}

// lateSettlement is a joining broker on a test clock that waits for an
// inviter's decision.
type lateSettlement struct {
	alice, bob *redeemOperatorFixture
	start      time.Time
	nanos      atomic.Int64
	ticks      chan time.Time
	asleep     atomic.Bool
	calls      atomic.Int32
	joiner     string
}

const lateJoin = "late-decision"

func (l *lateSettlement) now() time.Time { return time.Unix(0, l.nanos.Load()) }

func newLateSettlement(t *testing.T) *lateSettlement {
	t.Helper()
	l := &lateSettlement{start: time.Now(), ticks: make(chan time.Time)}
	l.nanos.Store(l.start.UnixNano())
	inviter, joining := settleConfig(), settleConfig()
	inviter.Clock, joining.Clock = l.now, l.now
	joining.SettleTick = l.ticks
	// Drive the slots from this test, so no wall-clock timer can slip in.
	joining.After = func(time.Duration) <-chan time.Time { return nil }
	dial := joining.Dial
	joining.Dial = func(ctx context.Context, address string) (net.Conn, error) {
		l.calls.Add(1)
		if l.asleep.Load() {
			return nil, errors.New("test inviter asleep")
		}
		return dial(ctx, address)
	}
	l.alice, l.bob = newRedeemOperator(t, inviter, ""), newRedeemOperator(t, joining, "")
	redeemReply(t, redeemCommand(l.bob, lateJoin, relayToPairing(t, l.alice), pairingOpen(l.alice.operatorFixture).Code))
	l.joiner = awaitRedeemState(t, l.bob, lateJoin, peer.JoinAwaitingAcceptance).Joiner
	return l
}

func (l *lateSettlement) tick(t *testing.T, elapsed time.Duration) {
	t.Helper()
	l.nanos.Store(l.start.Add(elapsed).UnixNano())
	select {
	case l.ticks <- l.now():
	case <-time.After(5 * time.Second):
		t.Fatal("automatic settlement worker stopped taking ticks")
	}
}

// ticksUntil ticks as the worker's ticker does, from one interval after from
// to end. The worker drains each pass before taking the next unbuffered tick,
// so the last one is sent twice.
func (l *lateSettlement) ticksUntil(t *testing.T, from, end time.Duration) {
	t.Helper()
	for at := from + hub.SettleInterval; at <= end; at += hub.SettleInterval {
		l.tick(t, at)
	}
	l.tick(t, end)
}

func checkLateSettlement(t *testing.T, delay time.Duration, offline bool, decision string) {
	t.Helper()
	l := newLateSettlement(t)
	l.asleep.Store(offline)
	for _, at := range hub.SettleSoon {
		l.tick(t, at)
	}
	l.ticksUntil(t, 0, delay)
	operatorEqual(t, "still pending before decision", settleSnapshot(t, pairingCommand(l.bob.operatorFixture, "status", "")).ContactsTotal, 0)
	before := l.calls.Load()
	snap := settleSnapshot(t, pairingCommand(l.alice.operatorFixture, decision, l.joiner))
	operatorEqual(t, "inviter has not delivered the decision yet", snap.Requests[0].DeliveredAt == nil, true)
	l.asleep.Store(false)
	// Let even a maximal backoff expire.
	l.ticksUntil(t, delay, delay+hub.SettleBackoffMax+2*hub.SettleInterval)
	final, _, err := l.bob.st.GetJoin(context.Background(), lateJoin)
	operatorNoError(t, err)
	if final.DecisionConfirmedAt.IsZero() {
		t.Fatalf("no automatic confirmation after %s (%s): state=%s, dials before decision=%d, later=%d", delay, decision, final.State, before-1, l.calls.Load()-before)
	}
	l.checkBothSides(t, final.State, decision)
}

func (l *lateSettlement) checkBothSides(t *testing.T, got peer.JoinState, decision string) {
	t.Helper()
	state, count := peer.JoinContact, 1
	if decision == "reject" {
		state, count = peer.JoinDeclined, 0
	}
	operatorEqual(t, "decision received", got, state)
	for _, f := range []*redeemOperatorFixture{l.alice, l.bob} {
		snapshot := settleSnapshot(t, pairingCommand(f.operatorFixture, "status", ""))
		operatorEqual(t, "contacts on each broker", snapshot.ContactsTotal, count)
		for _, c := range snapshot.Contacts {
			operatorEqual(t, "fully confirmed", c.Confirmed, true)
		}
	}
	inviter := settleSnapshot(t, pairingCommand(l.alice.operatorFixture, "status", ""))
	operatorEqual(t, "receipt delivered", inviter.Requests[0].DeliveredAt != nil, true)
}

// An inviter that decides late is asked less and less often, but at least
// about once an hour (#788).
func TestSettleOperatorAcceptancePendingRepliesGrowRarerAndNeverEnd(t *testing.T) {
	l := newLateSettlement(t)
	const day = 24 * time.Hour
	var from time.Duration
	for _, span := range []struct {
		until       time.Duration
		least, most int32
	}{
		{time.Hour, 11, 13}, // every five minutes
		{day / 2, 15, 30},
		{day, 10, 13}, // about once an hour
		{hub.SettleWindow, 6 * 20, 6 * 25},
		{hub.SettleWindow + day/2, 0, 0},
	} {
		before := l.calls.Load()
		l.ticksUntil(t, from, span.until)
		if n := l.calls.Load() - before; n < span.least || n > span.most {
			t.Errorf("from %s to %s asked %d times, want %d to %d", from, span.until, n, span.least, span.most)
		}
		from = span.until
	}
	operatorEqual(t, "pending creates no contact", settleSnapshot(t, pairingCommand(l.bob.operatorFixture, "status", "")).ContactsTotal, 0)
}
