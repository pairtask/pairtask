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
	for _, c := range out.PairingResult.Contacts {
		if c.IdentityKey != w.key {
			continue
		}
		if !c.Confirmed || c.UnpairedAt != nil || c.SpaceManaged {
			t.Fatalf("fixture is not a still-confirmed direct pairing: %+v", c)
		}
		data, err := json.Marshal(c)
		messageWorkerOK(t, err)
		var result map[string]json.RawMessage
		messageWorkerOK(t, json.Unmarshal(data, &result))
		var problem, address string
		if b := result["state"]; len(b) > 0 {
			messageWorkerOK(t, json.Unmarshal(b, &problem))
		}
		if b := result["failing_address"]; len(b) > 0 {
			messageWorkerOK(t, json.Unmarshal(b, &address))
		}
		messageSyncEqual(t, problem, "unreachable")
		messageSyncEqual(t, address, before.Destination)
		if len(result["last_worked"]) == 0 || c.Summary == nil || c.Summary.Sync.LastSuccess == nil {
			t.Fatal("last successful connection was lost")
		}
		if len(result["unpaired_by"]) != 0 {
			t.Error("unreachable has detach actor")
		}
		if len(result["state_since"]) == 0 {
			t.Error("unreachable lacks failure start time")
		}
		messageSyncEqual(t, c.Destination, before.Destination)
		return
	}
	t.Fatal("contact not listed")
}
