package bridge

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// No message has arrived. An account match is about the machine, not a
// signer. Two people named Sam in the same space are distinct accounts.
func TestRosterBeforeSigning(t *testing.T) {
	f := personDelivery{importedSealCase: newImportedSealCase(t)}
	f.checkBeforeSigning(t, false)
	f.roster(t, 1, false)
	f.checkBeforeSigning(t, false)
	pin, mark := f.roster(t, 2, true)
	f.checkBeforeSigning(t, true)
	f.refuseSwitch(t, 1, f.own)
	f.checkBeforeSigning(t, true)
	ok, err := f.db.SuspendSpaceMap(context.Background(), pin, mark)
	requireNoError(t, err)
	if !ok {
		t.Fatal("roster not suspended")
	}
	f.checkBeforeSigning(t, false)
	f.roster(t, 3, true)
	f.checkBeforeSigning(t, true)
	requireNoError(t, f.db.UnpinSpace(context.Background(), rosterSpace))
	f.checkBeforeSigning(t, false)
}

func (f personDelivery) checkBeforeSigning(t *testing.T, want bool) {
	t.Helper()
	v, err := f.db.PersonKeys(context.Background(), protocol.Message{ContactOp: protocol.ContactOpPersonKeys, ContactKey: f.contact}, 0)
	requireNoError(t, err)
	if v.Contact != f.contact || v.Pairing != 1 {
		t.Fatalf("wrong pairing: %+v", v)
	}
	data, err := json.Marshal(v)
	requireNoError(t, err)
	var got struct {
		Self bool                 `json:"pairbook_self"`
		Keys []protocol.PersonKey `json:"keys"`
	}
	requireNoError(t, json.Unmarshal(data, &got))
	if got.Self != want {
		t.Fatalf("want pairbook_self=%t before signing, got %s", want, data)
	}
	if got.Keys == nil || len(got.Keys) != 0 {
		t.Fatalf("want empty key list, got %s", data)
	}
}
