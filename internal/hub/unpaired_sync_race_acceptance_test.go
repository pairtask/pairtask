package hub

import (
	"github.com/pairtask/pairtask/internal/protocol"
	"testing"
)

// The dial worker can have passed messagePins and read the old contact
// immediately before the operator unpairs; markDialed happens afterwards.
// The old contact must not create a new current-generation retry.
func TestUnpairFencesDialWhichMarksAfterDetach(t *testing.T) {
	w := newControlWorkerFixture(t)
	_, err := w.raw.Exec("UPDATE peer_contacts SET invited=0 WHERE identity_key=?", w.key)
	messageWorkerOK(t, err)
	w.run(t)
	old := w.contact(t)
	out := addressAwait(t, w.submit(contactOpRequest(t, w, protocol.ContactOpUnpair)))
	messageSyncEqual(t, out.Type, protocol.TypeOperatorContactResult)
	token, current, _ := w.h.adoptDial(old)
	if current && w.h.recordDial(w.key, syncOutcome{token: token, failure: SyncUnreachable}) {
		t.Fatal("snapshot of ended pairing adopted a fresh retry after detachment")
	}
}

// A serving live link's already-completed round can race its stop. It
// must not make an old pairing look reached after an explicit detach.
func TestUnpairFencesServingRoundAfterDetach(t *testing.T) {
	w := newControlWorkerFixture(t)
	w.run(t)
	link, claimed := w.h.claimLive(w.key, true)
	if !claimed {
		t.Fatal("fixture serving link not claimed")
	}
	defer w.h.releaseLive(w.key, link)
	ended := addressAwait(t, w.submit(contactOpRequest(t, w, protocol.ContactOpUnpair)))
	messageSyncEqual(t, ended.Type, protocol.TypeOperatorContactResult)
	c := unpairedView(t, ended.PairingResult.Contacts, w.key)
	if c.Summary == nil || c.Summary.Sync.Live {
		t.Error("halted serving link is still shown as live after unpair")
	}
	before := w.h.MessageSyncStatus(w.key)
	w.h.recordRound(link)
	after := w.h.MessageSyncStatus(w.key)
	if !after.LastSuccess.Equal(before.LastSuccess) || !after.NextAt.Equal(before.NextAt) {
		t.Fatalf("late serving round updated the detached contact: before=%+v after=%+v", before, after)
	}
}
