package hub

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Unpair, block and allow at the hub (#507): what a space's reconcile may
// dial after each, and what the snapshot lists as blocked.

// contactOpRequest is op on the fixture's contact under its own ID; an
// unpair or a block carries the confirmation and the epoch.
func contactOpRequest(t *testing.T, w *controlWorkerFixture, op string) protocol.Message {
	t.Helper()
	frame := map[string]any{"type": "operator_contact", "contact_op": op, "contact_key": w.key, "message_id": "hub-" + op}
	if op != "allow" {
		frame["contact_confirm"], frame["contact_epoch"] = w.key, 1
	}
	wire, err := json.Marshal(frame)
	messageWorkerOK(t, err)
	var m protocol.Message
	messageWorkerOK(t, json.Unmarshal(wire, &m))
	return m
}

// spaceMayDial: a reconcile pass would dial the contact for a space.
func spaceMayDial(t *testing.T, w *controlWorkerFixture) bool {
	t.Helper()
	skip, err := w.h.skipDial(context.Background(), w.key)
	messageWorkerOK(t, err)
	return !skip
}

// An unpair is a choice to detach (#585): no space dials the contact
// until the operator connects through one; it isn't a block.
func TestUnpairDetachesTheContactFromItsSpaces(t *testing.T) {
	w := newControlWorkerFixture(t)
	w.run(t)
	messageSyncEqual(t, spaceMayDial(t, w), false) // paired: nothing to dial
	out := addressAwait(t, w.submit(contactOpRequest(t, w, "unpair")))
	messageSyncEqual(t, out.Type, "operator_contact_result")
	messageSyncEqual(t, len(out.PairingResult.Blocked), 0)
	messageSyncEqual(t, out.PairingResult.BlockAvailable, true)
	messageSyncEqual(t, spaceMayDial(t, w), false) // detached
	lifted, err := w.h.store.LiftDetach(context.Background(), w.key)
	messageWorkerOK(t, err)
	messageSyncEqual(t, lifted, true)
	messageSyncEqual(t, spaceMayDial(t, w), true) // connected through a space on purpose
}

func TestBlockRefusesTheContactUntilAllowed(t *testing.T) {
	w := newControlWorkerFixture(t)
	w.run(t)
	out := addressAwait(t, w.submit(contactOpRequest(t, w, "block")))
	messageSyncEqual(t, out.Type, "operator_contact_result")
	messageSyncEqual(t, out.ContactUnpaired != nil && out.ContactUnpaired.Changed, true)
	messageSyncEqual(t, len(out.PairingResult.Blocked), 1)
	messageSyncEqual(t, out.PairingResult.Blocked[0].IdentityKey, w.key)
	messageSyncEqual(t, out.PairingResult.Blocked[0].Source, "operator")
	messageSyncEqual(t, spaceMayDial(t, w), false)

	// An allow reaches the contact its block unpaired, and pairs nothing.
	out = addressAwait(t, w.submit(contactOpRequest(t, w, "allow")))
	messageSyncEqual(t, out.Type, "operator_contact_result")
	messageSyncEqual(t, out.ContactAllowed != nil && out.ContactAllowed.Lifted, true)
	messageSyncEqual(t, len(out.PairingResult.Blocked), 0)
	messageSyncEqual(t, spaceMayDial(t, w), true)
	paired, err := w.h.paired(context.Background(), w.key)
	messageWorkerOK(t, err)
	messageSyncEqual(t, paired, false)
}

// A dialer refused for as long as its peer blocked it (#507) backs off to
// the longest wait and no further, and dials again once that wait passed:
// an allow needs nothing from the dialer to recover.
func TestADialRefusedWhileBlockedIsTriedAgainAfterItsBackoff(t *testing.T) {
	h := newTestHub(t)
	t.Cleanup(h.authority.close)
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	h.SetSpaceTiming(SpaceTiming{Now: func() time.Time { return now }, After: func(time.Duration, func()) func() bool { return func() bool { return true } }})
	r := &spaceReconciler{retry: map[string]dialWait{}, dialing: map[string]bool{}}
	const target = "sha256:blocked-us"
	refused := errors.New("refused: the operator there blocked this workspace")
	for range 20 { // a block held for hours: every dial due is refused
		now = now.Add(dialBackoffMax)
		messageSyncEqual(t, r.claim(h, target), true)
		r.release(h, target, refused)
	}
	messageSyncEqual(t, r.retry[target].wait, dialBackoffMax)
	messageSyncEqual(t, r.claim(h, target), false) // not yet due
	now = now.Add(dialBackoffMax)                  // the peer allowed meanwhile; the next dial due goes out
	messageSyncEqual(t, r.claim(h, target), true)
	r.release(h, target, nil)
	_, waiting := r.retry[target]
	messageSyncEqual(t, waiting, false)
}

// A refused dial asks for a pass when its wait ends, one timer per target:
// the next refusal replaces it, a success or a stop cancels it, and the
// wake is only a poke, so the pass it brings checks the grant and the
// operator's block again like any other.
func TestARefusedDialWakesThePassWhenItsWaitEnds(t *testing.T) {
	h := newTestHub(t)
	t.Cleanup(h.authority.close)
	type timer struct {
		wait    time.Duration
		fire    func()
		stopped bool
	}
	var timers []*timer
	h.SetSpaceTiming(SpaceTiming{Now: time.Now, After: func(d time.Duration, f func()) func() bool {
		tm := &timer{wait: d, fire: f}
		timers = append(timers, tm)
		return func() bool { tm.stopped = true; return true }
	}})
	r := &spaceReconciler{kick: make(chan struct{}, 1), retry: map[string]dialWait{}, dialing: map[string]bool{}}
	refused := errors.New("refused")
	r.release(h, "a", refused)
	r.release(h, "a", refused)
	messageSyncEqual(t, len(timers), 2)
	messageSyncEqual(t, timers[0].stopped, true) // one live timer per target
	messageSyncEqual(t, timers[1].wait, 2*dialBackoffMin)
	timers[1].fire()
	timers[1].fire() // wakes coalesce: one pass is asked for
	messageSyncEqual(t, len(r.kick), 1)

	r.release(h, "a", nil)
	messageSyncEqual(t, timers[1].stopped, true)
	r.release(h, "b", refused)
	r.stopRetries()
	messageSyncEqual(t, timers[2].stopped, true)
}
