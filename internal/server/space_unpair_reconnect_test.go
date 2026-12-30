//go:build linux

package server

import (
	"strconv"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Two running brokers in one space (#507, #585): after either side
// unpairs, the space leaves them apart until that side connects through it
// on purpose, then connects them again, whichever dials; after a block it
// doesn't, until allowed; then a real message travels. The side that
// didn't act learns of the unpair from its notice or its next session, and
// a refused dial backs off, so a reconnect can take a while.

// spaceContactEpoch is n's pairing epoch with other when the space manages
// an active pairing neither side ended, else 0.
func spaceContactEpoch(t *testing.T, n, other autoNode) int64 {
	t.Helper()
	var epoch int64
	rows, err := n.db.Query(`SELECT p.pairing_epoch FROM space_contacts s JOIN peer_contacts p ON s.workspace = p.identity_key AND s.epoch = p.pairing_epoch
WHERE s.workspace = ? AND p.unpaired_at = '' AND p.peer_state != 'unpaired'`, other.key)
	operatorNoError(t, err)
	defer rows.Close()
	if rows.Next() {
		operatorNoError(t, rows.Scan(&epoch))
	}
	return epoch
}

// awaitSpaceReconnect waits until both sides hold a space-managed pairing
// newer than the epoch before. When b, the side that didn't act, is the
// one that dials (the lower key), it asks for a session first, as its
// operator's sync does: it learns of the unpair then, where waiting for
// its own next session would take half a minute. When a dials, its notice
// reaches b at once, and a sync would only delay that notice.
func awaitSpaceReconnect(t *testing.T, a, b autoNode, before int64) {
	t.Helper()
	if b.key < a.key {
		b.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpSync, ContactKey: a.key, MessageID: "learn-" + a.key[:15]})
	}
	start := time.Now()
	deadline := start.Add(100 * time.Second)
	for time.Now().Before(deadline) {
		if spaceContactEpoch(t, a, b) > before && spaceContactEpoch(t, b, a) > before {
			t.Logf("connected again after %s", time.Since(start).Round(time.Millisecond))
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the space didn't connect them again: epochs %d and %d, were %d", spaceContactEpoch(t, a, b), spaceContactEpoch(t, b, a), before)
}

// contactChange sends n's operator op on other, with what an unpair or a
// block must confirm.
func contactChange(t *testing.T, n, other autoNode, op string) {
	t.Helper()
	m := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: op, ContactKey: other.key, MessageID: "reconnect-" + op}
	if op != protocol.ContactOpAllow {
		operatorNoError(t, n.db.QueryRow("SELECT pairing_epoch FROM peer_contacts WHERE identity_key = ?", other.key).Scan(&m.ContactEpoch))
		m.ContactConfirm = other.key
	}
	if out := n.send(m); out.Type != protocol.TypeOperatorContactResult {
		t.Fatalf("%s: %s %s", op, out.Code, out.Detail)
	}
}

// eachSide runs check on a fresh pair twice: with the lower key acting,
// which is the side that dials, and with the higher.
func eachSide(t *testing.T, check func(t *testing.T, n, other autoNode)) {
	for _, side := range []string{"the lower key acts", "the higher key acts"} {
		t.Run(side, func(t *testing.T) {
			t.Parallel()
			p := newAutoPair(t)
			n, other := p.low, p.high
			if side == "the higher key acts" {
				n, other = other, n
			}
			check(t, n, other)
			remoteReplyRoundTrip(t, []instantSide{{n.redeemOperatorFixture, other.key}, {other.redeemOperatorFixture, n.key}})
		})
	}
}

func TestSpaceStaysOutAfterUnpairUntilConnected(t *testing.T) {
	eachSide(t, func(t *testing.T, n, other autoNode) {
		before := spaceContactEpoch(t, n, other)
		contactChange(t, n, other, protocol.ContactOpUnpair)
		time.Sleep(2 * time.Second) // passes run on every change: a detached workspace stays out
		operatorEqual(t, "pairing after the unpair", spaceContactEpoch(t, n, other), int64(0))
		var epoch int64
		operatorNoError(t, n.db.QueryRow("SELECT pairing_epoch FROM peer_contacts WHERE identity_key = ?", other.key).Scan(&epoch))
		connected := useSpaceRoute(t, n, other, routeChoice{epoch, autoSpaceID, "connect-" + n.key[:15]})
		operatorEqual(t, "connect accepted", connected.text("type"), protocol.TypeOperatorContactResult)
		awaitSpaceReconnect(t, n, other, before)
	})
}

func TestSpaceStaysOutWhileBlockedAndReconnectsOnceAllowed(t *testing.T) {
	eachSide(t, func(t *testing.T, n, other autoNode) {
		before := spaceContactEpoch(t, n, other)
		contactChange(t, n, other, protocol.ContactOpBlock)
		time.Sleep(2 * time.Second) // passes run on every change: a blocked workspace stays out
		operatorEqual(t, "pairing while blocked", spaceContactEpoch(t, n, other), int64(0))
		contactChange(t, n, other, protocol.ContactOpAllow)
		awaitSpaceReconnect(t, n, other, before)
	})
}

// Right after a pairing, its first message round may run or be refused while
// the other side ends it. The notice must not cross a question about it and
// be refused for a minute (#799): without the fix one run in five was.
func TestAnUnpairRightAfterThePairingArrivesAtOnce(t *testing.T) {
	for i := range 8 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			p := newAutoPair(t)
			contactChange(t, p.high, p.low, protocol.ContactOpUnpair)
			began := time.Now()
			for {
				ended, err := p.low.st.EndedByPeer(t.Context(), p.high.key)
				operatorNoError(t, err)
				if ended {
					return
				}
				if time.Since(began) > 10*time.Second { // a refused notice waits for a tick, or a minute
					t.Fatal("ten seconds later the other side still doesn't know")
				}
				time.Sleep(20 * time.Millisecond)
			}
		})
	}
}
