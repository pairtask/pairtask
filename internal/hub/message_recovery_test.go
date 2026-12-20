package hub

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/space"
)

func longRetry(now time.Time) MessageSync {
	last := now.Add(-15 * time.Minute)
	return MessageSync{Dials: true, Failures: 6, LastFailure: SyncUnreachable, LastAttempt: last,
		FailingSince: last.Add(-time.Hour), NextAt: now.Add(40 * time.Minute)}
}

func keepRetry(h *Hub, contact string, s MessageSync) {
	h.msgs.mu.Lock()
	defer h.msgs.mu.Unlock()
	*h.msgs.syncOf(contact) = s
}

func readPresence(f partialGivenFixture, online bool) {
	f.directory.rows = f.rows("Peer", "Self")
	f.directory.rows[0].Workspaces[0].Online = online
	f.f.h.fetchStatus(context.Background(), f.f.pin, f.directory)
}

// The ordinary heartbeat read supplies the hint. It must not manufacture a
// successful round or change whether this side dials.
func TestMessageRecoveryAfterAVisibleSpacePeerReturns(t *testing.T) {
	f := newPartialGivenFixture(t)
	h := f.f.h
	failed := longRetry(h.contactNow())
	keepRetry(h, f.other, failed)
	readPresence(f, false)
	messageSyncEqual(t, h.MessageSyncStatus(f.other), failed)
	readPresence(f, true)
	due := failed
	due.NextAt = time.Time{}
	messageSyncEqual(t, h.MessageSyncStatus(f.other), due)

	// Another failure while the peer stays online still backs off.
	keepRetry(h, f.other, failed)
	readPresence(f, true)
	messageSyncEqual(t, h.MessageSyncStatus(f.other), failed)
}

func TestMessageRecoveryIgnoresFirstPartialFailedAndOutOfMapReports(t *testing.T) {
	f := newPartialGivenFixture(t)
	h := f.f.h
	failed := longRetry(h.contactNow())
	keepRetry(h, f.other, failed)
	keepRetry(h, "outside", failed)
	readPresence(f, true)
	messageSyncEqual(t, h.MessageSyncStatus(f.other), failed)

	f.directory.rows = f.rows("Peer", "Self")
	f.directory.rows[0].Workspaces = append(f.directory.rows[0].Workspaces, space.WorkspaceStatus{Workspace: "outside"})
	h.fetchStatus(context.Background(), f.f.pin, f.directory)
	f.directory.rows = f.rows("Peer", "")
	f.directory.rows[0].Workspaces[0].Online = true
	h.fetchStatus(context.Background(), f.f.pin, f.directory)
	messageSyncEqual(t, h.MessageSyncStatus(f.other), failed)
	f.directory.err = errors.New("offline")
	readPresence(f, true)
	messageSyncEqual(t, h.MessageSyncStatus(f.other), failed)
	f.directory.err = nil
	f.directory.rows = f.rows("Peer", "Self")
	f.directory.rows[0].Workspaces = append(f.directory.rows[0].Workspaces, space.WorkspaceStatus{Workspace: "outside", Online: true})
	h.fetchStatus(context.Background(), f.f.pin, f.directory)
	messageSyncEqual(t, h.MessageSyncStatus("outside"), failed)
}

func TestMessageRecoveryLeavesOtherRetrySchedulesAlone(t *testing.T) {
	f := newPartialGivenFixture(t)
	h := f.f.h
	initial := longRetry(h.contactNow())
	for name, modify := range map[string]func(*MessageSync){
		"passive":            func(s *MessageSync) { s.Dials = false },
		"soon":               func(s *MessageSync) { s.NextAt = h.contactNow().Add(10 * time.Second) },
		"healthy":            func(s *MessageSync) { s.LastFailure, s.Failures = "", 0 },
		"refused":            func(s *MessageSync) { s.LastFailure = SyncRefused },
		"repair":             func(s *MessageSync) { s.LastFailure = SyncOtherPairing },
		"wrong identity":     func(s *MessageSync) { s.LastFailure = SyncPinMismatch },
		"clock stepped back": func(s *MessageSync) { s.LastAttempt = h.contactNow().Add(time.Hour) },
	} {
		t.Run(name, func(t *testing.T) {
			s := initial
			modify(&s)
			keepRetry(h, f.other, s)
			readPresence(f, false)
			readPresence(f, true)
			messageSyncEqual(t, h.MessageSyncStatus(f.other), s)
		})
	}
}

func TestMessageRecoveryAfterARecentAttemptKeepsTheMinimumWait(t *testing.T) {
	now := time.Now().UTC()
	s := longRetry(now)
	s.LastAttempt = now.Add(-15 * time.Second)
	want := s
	want.NextAt = s.LastAttempt.Add(messageBackoffMin)
	s.retryEarlier(now)
	messageSyncEqual(t, s, want)
	s.retryEarlier(now.Add(time.Second))
	messageSyncEqual(t, s, want)
}

func TestMessageRecoveryOnRelayReopenOnlyTouchesThatRoute(t *testing.T) {
	h := newTestHub(t)
	now := h.contactNow()
	relay, other := strings.Repeat("a", 32), strings.Repeat("b", 32)
	for contact, destination := range map[string]string{
		"matching": relayRoute{"s", relay, "sha256:peer"}.destination(),
		"space":    relayRoute{"another", relay, "sha256:peer"}.destination(),
		"relay":    relayRoute{"s", other, "sha256:peer"}.destination(),
		"direct":   "peer:443",
	} {
		s := longRetry(now)
		s.dest = destination
		keepRetry(h, contact, s)
	}
	h.relayOpened("s", relay)
	messageSyncEqual(t, h.MessageSyncStatus("matching").NextAt, longRetry(now).NextAt)
	h.relays.failed("s", context.DeadlineExceeded, now)
	h.relayOpened("s", relay)
	messageSyncEqual(t, h.MessageSyncStatus("matching").NextAt, time.Time{})
	for _, key := range []string{"space", "relay", "direct"} {
		messageSyncEqual(t, h.MessageSyncStatus(key).NextAt, longRetry(now).NextAt)
	}
}

func TestMessageRecoveryOnWorkerGap(t *testing.T) {
	h := newTestHub(t)
	now := time.Now().UTC()
	h.SetPairing(PairingConfig{Clock: func() time.Time { return now }})
	s := longRetry(now)
	s.LastFailure = SyncClosed
	keepRetry(h, "peer", s)
	keepRetry(h, "live", s)
	keepRetry(h, "busy", s)
	link, ok := h.claimLive("live", false)
	messageSyncEqual(t, ok, true)
	defer h.releaseLive("live", link)
	done, ok := h.beginMessages("busy")
	messageSyncEqual(t, ok, true)
	defer done(false)

	watch := recoveryWatch{lastTick: now.Add(-MessageActiveInterval)}
	watch.tick(h)
	messageSyncEqual(t, watch.lastTick, now)
	messageSyncEqual(t, h.MessageSyncStatus("peer"), s)
	now = now.Add(2 * time.Minute)
	watch.tick(h)
	messageSyncEqual(t, h.MessageSyncStatus("peer").NextAt, time.Time{})
	messageSyncEqual(t, h.MessageSyncStatus("busy"), s)
	messageSyncEqual(t, h.MessageSyncStatus("live").NextAt, s.NextAt)

	h.SetPaused(true)
	keepRetry(h, "peer", s)
	now = now.Add(2 * time.Minute)
	watch.tick(h)
	messageSyncEqual(t, h.MessageSyncStatus("peer"), s)
	messageSyncEqual(t, watch.addresses == nil, true)
}

func TestMessageRecoveryOnlyOnNewUsableLocalAddress(t *testing.T) {
	address := func(s string) net.Addr {
		ip, network, err := net.ParseCIDR(s)
		messageWorkerOK(t, err)
		network.IP = ip
		return network
	}
	a, b := address("192.0.2.10/24"), address("2001:db8::1/64")
	var watch recoveryWatch
	messageSyncEqual(t, watch.newAddress([]net.Addr{a, b}, nil), false)
	messageSyncEqual(t, watch.newAddress([]net.Addr{b, a}, nil), false)
	messageSyncEqual(t, watch.newAddress(nil, errors.New("unavailable")), false)
	messageSyncEqual(t, watch.newAddress([]net.Addr{a}, nil), false)
	messageSyncEqual(t, watch.newAddress([]net.Addr{a, address("127.0.0.1/8"), address("fe80::1/64")}, nil), false)
	messageSyncEqual(t, watch.newAddress([]net.Addr{a, b}, nil), true)
	messageSyncEqual(t, watch.newAddress([]net.Addr{a, b}, nil), false)
	messageSyncEqual(t, watch.newAddress(nil, nil), false)
	messageSyncEqual(t, watch.newAddress([]net.Addr{a}, nil), true)
}
