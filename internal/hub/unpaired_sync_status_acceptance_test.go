package hub

import (
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A tombstone keeps message history and its historical address, but must
// not advertise a current dialer or the previous pairing's retry state.
func TestUnpairedContactDoesNotAdvertiseActiveSyncRetries(t *testing.T) {
	w := newControlWorkerFixture(t)
	_, err := w.raw.Exec("UPDATE peer_contacts SET invited=0 WHERE identity_key=?", w.key)
	messageWorkerOK(t, err)
	w.run(t)
	w.h.msgs.mu.Lock()
	s := w.h.msgs.syncOf(w.key)
	s.Dials = true
	s.Failures = 560
	s.LastFailure = SyncUnreachable
	s.LastAttempt = w.h.pair.cfg.Clock()
	s.NextAt = s.LastAttempt.Add(time.Minute)
	w.h.msgs.mu.Unlock()
	out := addressAwait(t, w.submit(contactOpRequest(t, w, protocol.ContactOpUnpair)))
	messageSyncEqual(t, out.Type, protocol.TypeOperatorContactResult)
	if _, _, ok := w.h.dialedContact(context.Background(), w.key); ok {
		t.Fatal("ordinary message sync admitted unpaired contact")
	}
	requireEndedSync(t, unpairedView(t, out.PairingResult.Contacts, w.key))
}

// unpairedView is key's contact in the snapshot, its unpair committed.
func unpairedView(t *testing.T, contacts []protocol.PairingContactView, key string) protocol.PairingContactView {
	t.Helper()
	for _, c := range contacts {
		if c.IdentityKey != key {
			continue
		}
		if c.Confirmed || c.UnpairedAt == nil {
			t.Fatalf("unpair did not commit: %+v", c)
		}
		return c
	}
	t.Fatal("unpaired history vanished")
	return protocol.PairingContactView{}
}

// requireEndedSync: nothing dials the contact, and the ended pairing's
// retries aren't shown as current.
func requireEndedSync(t *testing.T, c protocol.PairingContactView) {
	t.Helper()
	if c.Dials {
		t.Error("tombstone still advertises active dialer")
	}
	if c.Summary == nil {
		t.Fatal("missing contact summary")
	}
	if sync := c.Summary.Sync; retrying(sync) {
		t.Errorf("old pairing's failures still shown as current retry state: %+v", sync)
	}
}

// retrying: the sync view shows a dialer, a next retry or failures.
func retrying(s protocol.ContactSyncView) bool {
	return s.Dials || s.NextAt != nil || s.Failures != 0 || s.LastFailure != ""
}

// An in-flight dial from the ended epoch can finish after unpair.
// It must not renew its token and recreate a retry against the tombstone.
func TestUnpairedContactDiscardsLateDialOutcome(t *testing.T) {
	w := newControlWorkerFixture(t)
	_, err := w.raw.Exec("UPDATE peer_contacts SET invited=0 WHERE identity_key=?", w.key)
	messageWorkerOK(t, err)
	w.run(t)
	token, current, _ := w.h.adoptDial(w.contact(t))
	if !current {
		t.Fatal("fixture dial was not adopted")
	}
	out := addressAwait(t, w.submit(contactOpRequest(t, w, protocol.ContactOpUnpair)))
	messageSyncEqual(t, out.Type, protocol.TypeOperatorContactResult)
	if w.h.recordDial(w.key, syncOutcome{token: token, failure: SyncUnreachable}) {
		t.Fatal("stale dial outcome was recorded after unpair")
	}
}
