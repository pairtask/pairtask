//go:build linux

package server

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/hub"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestControlFallbackAcceptanceRefusedMessageDialLearnsNoAddressPause(t *testing.T) {
	cfg := redeemConfig()
	cfg.MessageTick = make(chan time.Time)
	inviter := newRedeemOperator(t, cfg, "")
	trace := &fallbackTrace{start: time.Now()}
	cfg = redeemConfig()
	cfg.MessageTick = make(chan time.Time)
	cfg.Dial = trace.dial
	dialer := newRedeemOperator(t, cfg, "")
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("fallback dials=%d\n%s", trace.calls.Load(), trace.events.String())
			logFallbackSessions(t, "dialer", dialer.logs)
			logFallbackSessions(t, "receiver", inviter.logs)
		}
	})
	a, err := inviter.h.PairingEndpoint()
	operatorNoError(t, err)
	b, err := dialer.h.PairingEndpoint()
	operatorNoError(t, err)
	messageConfirm(inviter, b.Identity, 1)
	messageConfirm(dialer, a.Identity, 1)
	destination := relayToPairing(t, inviter)
	_, err = dialer.db.Exec(`UPDATE peer_contacts SET destination=?,joined=1,invited=0 WHERE identity_key=?`, destination, a.Identity.Fingerprint())
	operatorNoError(t, err)
	bound, err := inviter.st.PeerMessages().Admit(context.Background(), b.Identity.Fingerprint())
	operatorNoError(t, err)
	operatorNoError(t, bound.SawVersion(context.Background(), 9))
	pauseServerContact(t, inviter, b.Identity.Fingerprint(), true)
	req := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpSend, ContactKey: a.Identity.Fingerprint(), ContactText: "never imported", MessageID: "refused-then-control"}
	req.Seal = dialer.seal(req)
	trace.record("submit after pausing receiver")
	reply := dialer.h.SubmitOperator(context.Background(), 0, req)
	operatorEqual(t, "outgoing queued", reply.Type, protocol.TypeOperatorContactResult)
	trace.awaitPause(t, dialer, a.Identity.Fingerprint())
	operatorEqual(t, "one message dial and one control dial", trace.calls.Load(), int32(2))
	operatorEqual(t, "no imported content at paused receiver", inviter.countInboundPeerMessages(), 0)
}

// The dial worker and the test goroutine share this timeline. redeemLogs
// synchronizes their writes and the diagnostic snapshot on failure.
type fallbackTrace struct {
	start  time.Time
	calls  atomic.Int32
	events redeemLogs
}

func (trace *fallbackTrace) record(format string, args ...any) {
	fmt.Fprintf(&trace.events, "+%s %s\n", time.Since(trace.start).Round(time.Microsecond), fmt.Sprintf(format, args...))
}

func (trace *fallbackTrace) dial(ctx context.Context, destination string) (net.Conn, error) {
	n := trace.calls.Add(1)
	trace.record("dial %d started", n)
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", destination)
	trace.record("dial %d returned TCP error class=%s", n, hub.SyncClass(err))
	return conn, err
}

func (trace *fallbackTrace) awaitPause(t *testing.T, f *redeemOperatorFixture, key string) {
	t.Helper()
	start := time.Now()
	last, longest := start, time.Duration(0)
	var previous string
	for reads := 1; ; reads++ {
		var state string
		err := f.db.QueryRow(`SELECT peer_state FROM peer_contacts WHERE identity_key=?`, key).Scan(&state)
		now := time.Now()
		longest = max(longest, now.Sub(last))
		last = now
		if reads == 1 || previous != state {
			trace.record("read %d peer_state=%q", reads, state)
			previous = state
		}
		if err == nil && state == "paused" {
			return
		}
		if now.Sub(start) > 3*time.Second {
			status := f.h.MessageSyncStatus(key)
			t.Fatalf("refused ordinary dial never learned remote pause: state=%q err=%v elapsed=%s reads=%d longest_gap=%s last_failure=%q failures=%d live=%t",
				state, err, now.Sub(start), reads, longest, status.LastFailure, status.Failures, status.Live)
		}
		time.Sleep(time.Millisecond)
	}
}

// Keep control errors and refusal reasons, without dumping unrelated broker logs.
func logFallbackSessions(t *testing.T, side string, logs *redeemLogs) {
	t.Helper()
	for line := range strings.SplitSeq(logs.String(), "\n") {
		if strings.Contains(line, `msg="control session`) || strings.Contains(line, `msg="message sync`) {
			t.Logf("%s: %s", side, line)
		}
	}
}
