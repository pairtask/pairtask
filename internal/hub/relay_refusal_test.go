package hub

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
)

// A relay without room is named beside the class older apps read, and goes
// with the next outcome of any kind.
func TestSyncNamesTheRelaysRefusal(t *testing.T) {
	h := newTestHub(t)
	h.msgs.init()
	ended := func(err error) protocol.ContactSyncView {
		t.Helper()
		if !h.recordDial("peer", failedWith(dialToken{}, err)) {
			t.Fatal("outcome not recorded")
		}
		return h.contactSyncView("peer")
	}
	for err, want := range map[error]string{
		space.RelayRefusal{Reason: space.RelaySpaceFull}: protocol.RelaySpaceFull,
		space.RelayRefusal{Reason: space.RelayIsFull}:    protocol.RelayFull,
		space.ErrRelayFull:     protocol.RelayNoReason,
		space.ErrRelayDeclined: protocol.RelayMachineBusy,
		space.ErrRelayOffline:  "",
		errors.New("no route"): "",
	} {
		got := ended(errUnreachable{err})
		if got.RelayRefusal != want || got.LastFailure != SyncUnreachable {
			t.Errorf("%v: refusal %q, class %q", err, got.RelayRefusal, got.LastFailure)
		}
	}
	ended(errUnreachable{space.ErrRelayFull})
	h.recordDial("peer", syncOutcome{active: true})
	if got := h.contactSyncView("peer"); got.RelayRefusal != "" {
		t.Errorf("a session that got through still names %q", got.RelayRefusal)
	}
	ended(errUnreachable{space.ErrRelayFull})
	h.retireSync("peer", 1)
	if got := h.contactSyncView("peer"); got.RelayRefusal != "" {
		t.Errorf("an ended pairing still names %q", got.RelayRefusal)
	}
}

func TestSlotHealthNamesTheRelaysRefusal(t *testing.T) {
	var r relayHealth
	r.failed("one", space.RelayRefusal{Reason: space.RelayWorkspaceFull}, time.Now())
	if got := r.of("one"); got.Refusal != protocol.RelayWorkspaceFull || got.Cause != protocol.RelayCauseUnreachable {
		t.Errorf("%+v", got)
	}
	r.failed("one", errNoRelays, time.Now())
	if got := r.of("one"); got.Refusal != "" {
		t.Errorf("kept %q for another failure", got.Refusal)
	}
}

// A relay can also end a link that was open. It reads like a refused dial,
// and the log names the reason in a fixed word.
func TestARelayThatEndsALinkIsNamedTheSameWay(t *testing.T) {
	for reason, want := range map[error]string{
		space.RelayRefusal{Reason: space.RelayIsFull}: protocol.RelayFull,
		space.ErrRelayFull:                            protocol.RelayNoReason,
	} {
		for how, err := range map[string]error{"dial": errUnreachable{reason}, "open link": fmt.Errorf("messaging: read: %w", reason)} {
			if o := failedWith(dialToken{}, err); o.failure != SyncUnreachable || o.relay != want {
				t.Errorf("%s: %+v", how, o)
			}
			if fields := fmt.Sprint(SyncFields(err)); !strings.Contains(fields, "relay "+want) {
				t.Errorf("%s logs %s", how, fields)
			}
		}
	}
	if fields := fmt.Sprint(SyncFields(errUnreachable{errors.New("no route")})); strings.Contains(fields, "relay") {
		t.Errorf("another failure logs %s", fields)
	}
}

// An expired offer doesn't tell us whether the machine is still there
// (#820). Keep the usual status, actions and retry schedule.
func TestAnUnansweredRelayOfferIsNamedOnlyInTheLog(t *testing.T) {
	err := errUnreachable{fmt.Errorf("remote text: %w", space.ErrRelayNoAccept)}
	if o := failedWith(dialToken{}, err); o.failure != SyncUnreachable || o.relay != "" {
		t.Errorf("wrong status for an expired offer: %+v", o)
	}
	if got := fmt.Sprint(SyncFields(err)); got != "[class unreachable detail  relay accept_timeout]" {
		t.Errorf("log fields %q", got)
	}
	if got := fmt.Sprint(SyncFields(errUnreachable{space.ErrRelayOffline})); strings.Contains(got, "relay") {
		t.Errorf("offline machine logs %q", got)
	}
}
