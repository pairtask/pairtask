package hub

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestConfirmedDirectUnreachableReportsAddressNotUnpaired(t *testing.T) {
	w := newControlWorkerFixture(t)
	_, err := w.raw.Exec("UPDATE peer_contacts SET invited=0 WHERE identity_key=?", w.key)
	messageWorkerOK(t, err)
	w.run(t)
	before := w.contact(t)
	token, current, _ := w.h.adoptDial(before)
	if !current {
		t.Fatal("fixture dial wasn't adopted")
	}
	w.h.msgs.mu.Lock()
	w.h.msgs.syncOf(w.key).LastSuccess = w.h.pair.cfg.Clock().Add(-time.Hour)
	w.h.msgs.mu.Unlock()
	if !w.h.recordDial(w.key, syncOutcome{token: token, failure: SyncUnreachable}) {
		t.Fatal("fixture failure not recorded")
	}
	out := addressAwait(t, w.submit(protocol.Message{Type: protocol.TypeOperatorPairing, PairingOp: protocol.PairingOpList, MessageID: "route-status"}))
	if out.PairingResult == nil {
		t.Fatalf("pairing status failed: %s %s", out.Code, out.Detail)
	}
	c := findRouteContact(t, out.PairingResult.Contacts, w.key)
	assertConfirmedDirect(t, c)
	assertUnreachableWire(t, c, before.Destination)
}

func findRouteContact(t *testing.T, contacts []protocol.PairingContactView, key string) protocol.PairingContactView {
	t.Helper()
	for _, c := range contacts {
		if c.IdentityKey == key {
			return c
		}
	}
	t.Fatal("contact not listed")
	return protocol.PairingContactView{}
}
func assertConfirmedDirect(t *testing.T, c protocol.PairingContactView) {
	t.Helper()
	messageSyncEqual(t, c.Confirmed, true)
	messageSyncEqual(t, c.UnpairedAt == nil, true)
	messageSyncEqual(t, c.SpaceManaged, false)
}
func assertUnreachableWire(t *testing.T, c protocol.PairingContactView, destination string) {
	t.Helper()
	data, err := json.Marshal(c)
	messageWorkerOK(t, err)
	var result map[string]json.RawMessage
	messageWorkerOK(t, json.Unmarshal(data, &result))
	messageSyncEqual(t, decodeRouteString(t, result["state"]), "unreachable")
	messageSyncEqual(t, decodeRouteString(t, result["failing_address"]), destination)
	assertRouteTimes(t, c, result)
	messageSyncEqual(t, c.Destination, destination)
}
func decodeRouteString(t *testing.T, b json.RawMessage) string {
	t.Helper()
	var value string
	if len(b) > 0 {
		messageWorkerOK(t, json.Unmarshal(b, &value))
	}
	return value
}
func assertRouteTimes(t *testing.T, c protocol.PairingContactView, result map[string]json.RawMessage) {
	t.Helper()
	if len(result["last_worked"]) == 0 {
		t.Fatal("last successful connection was lost on wire")
	}
	if c.Summary == nil {
		t.Fatal("missing sync summary")
	}
	if c.Summary.Sync.LastSuccess == nil {
		t.Fatal("last successful connection was lost from sync summary")
	}
	if len(result["unpaired_by"]) != 0 {
		t.Error("unreachable has detach actor")
	}
	if len(result["state_since"]) == 0 {
		t.Error("unreachable lacks failure start time")
	}
}
