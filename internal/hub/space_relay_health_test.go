package hub

import (
	"context"
	"crypto"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
)

// A slot that can't open shows on the space's pin: since when, and why
// as a class; the run's start holds across passes, and an open ends it
// (desktop#138).
func TestRelaySlotHealthShowsOnThePin(t *testing.T) {
	r := newFailingRelay(t)
	if got := r.health(); got != nil {
		t.Fatalf("before any try, the pin says %+v", *got)
	}
	r.try()
	first := r.health()
	if !failingFor(first, protocol.RelayCauseTimeout) {
		t.Fatalf("after a timed-out try, the pin says %+v", first)
	}
	time.Sleep(2 * time.Millisecond)
	r.try()
	if again := r.health(); !again.FailingSince.Equal(*first.FailingSince) {
		t.Errorf("a second failure moved the run's start: %v, then %v", *first.FailingSince, *again.FailingSince)
	}
	r.f.f.h.relays.opened(r.id, time.Now())
	if open := r.health(); !openNow(open) {
		t.Errorf("once open, the pin says %+v", open)
	}
}

// failingRelay is a space whose relay list times out, and its slots.
type failingRelay struct {
	f     partialGivenFixture
	slots relaySlots
	id    string
}

func newFailingRelay(t *testing.T) *failingRelay {
	f := newPartialGivenFixture(t)
	timeout := fmt.Errorf("get relays: %w", context.DeadlineExceeded)
	dir := relayListDirectory{partialGivenDirectory: partialGivenDirectory{f.f.d, f.directory}, err: timeout}
	f.f.h.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) { return dir, nil }})
	return &failingRelay{f: f, slots: relaySlots{h: f.f.h, live: map[string]*relaySlot{}}, id: f.f.pin.Space}
}

func (r *failingRelay) try() { r.slots.keep(context.Background(), r.id) }

func (r *failingRelay) health() *protocol.SpaceRelayHealth {
	return r.f.f.h.labelledPinView(r.f.f.pin, nil).Relay
}

func failingFor(h *protocol.SpaceRelayHealth, cause string) bool {
	return h != nil && h.FailingSince != nil && h.Cause == cause && h.LastOpen == nil
}

func openNow(h *protocol.SpaceRelayHealth) bool {
	return h != nil && h.FailingSince == nil && h.Cause == "" && h.LastOpen != nil
}

// Causes are classes, never the error's text, which can name hosts.
func TestRelayCauseIsAClass(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("relays: %w", context.DeadlineExceeded), protocol.RelayCauseTimeout},
		{errNoRelays, protocol.RelayCauseNoRelay},
		{errors.New("dial tcp relay.example:443: connection refused"), protocol.RelayCauseUnreachable},
	} {
		if got := relayCause(c.err); got != c.want {
			t.Errorf("relayCause(%v) = %q, want %q", c.err, got, c.want)
		}
	}
}

// A space no longer listened in (left, hosted, or the switch paused)
// drops what was known of its slot.
func TestRelayHealthForgetsUnwantedSpaces(t *testing.T) {
	var r relayHealth
	r.failed("a", context.DeadlineExceeded, time.Now())
	r.opened("b", time.Now())
	r.forget(map[string]bool{"b": true})
	if r.of("a") != nil || r.of("b") == nil {
		t.Errorf("after forget, a=%v b=%v", r.of("a"), r.of("b"))
	}
	r.forget(nil)
	if r.of("b") != nil {
		t.Error("paused: b's slot is still reported")
	}
}

// An inbound session's end is logged with its class (a fixed token):
// "none" for no error, a timeout as one even under other wrapping.
func TestSyncClassForLogLines(t *testing.T) {
	if got := SyncClass(nil); got != "none" {
		t.Errorf("SyncClass(nil) = %q", got)
	}
	if got := SyncClass(fmt.Errorf("read frame: %w", context.DeadlineExceeded)); got != SyncTimeout {
		t.Errorf("a deadline classed %q", got)
	}
}
