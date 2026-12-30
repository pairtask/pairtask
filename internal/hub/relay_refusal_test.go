package hub

import (
	"errors"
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
