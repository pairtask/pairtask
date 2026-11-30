package hub

import (
	"context"
	"encoding/json"
	"testing"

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

func TestUnpairLeavesTheContactForItsSpaces(t *testing.T) {
	w := newControlWorkerFixture(t)
	w.run(t)
	messageSyncEqual(t, spaceMayDial(t, w), false) // paired: nothing to dial
	out := addressAwait(t, w.submit(contactOpRequest(t, w, "unpair")))
	messageSyncEqual(t, out.Type, "operator_contact_result")
	messageSyncEqual(t, len(out.PairingResult.Blocked), 0)
	messageSyncEqual(t, out.PairingResult.BlockAvailable, true)
	messageSyncEqual(t, spaceMayDial(t, w), true)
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
