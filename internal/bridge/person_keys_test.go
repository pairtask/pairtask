package bridge

import (
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
	"github.com/pairtask/pairtask/internal/store"
)

func TestPersonKeysLiveAndReplay(t *testing.T) {
	f := newImportedSealCase(t)
	body, root := signedImportMessage(t, signedImportArgs{true, f.contact, f.own, f.workspace, f.now})
	m := f.importMessage(t, body)
	ctx := context.Background()
	c := &Client{protocolVersion: protocol.Version, agentID: "alpha", ownWorkspace: f.own, roots: []protocol.SigningRoot{root}}
	change := func(op string) {
		t.Helper()
		id, err := f.db.RecordOperatorAudit(ctx, store.OperatorAudit{Action: op, Scope: f.contact, Result: store.AuditPending})
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.db.PersonKeys(ctx, protocol.Message{ContactOp: op, ContactKey: f.contact, ContactEpoch: 1, ContactText: root.KeyID}, id)
		if err != nil {
			t.Fatal(err)
		}
	}
	check := func(msg protocol.Message, state signing.State, self bool) {
		t.Helper()
		r, err := f.db.DeliveryRoot(ctx, msg, root.KeyID)
		if err != nil {
			t.Fatal(err)
		}
		msg.SigningRoots = []protocol.SigningRoot{r}
		out := c.verified(msg)
		v := out.Verification
		if v.OperatorDelegate || out.Origin != protocol.OriginRemote || v.State != state || (v.Signer != nil && v.Signer.SamePerson != nil) != self {
			t.Fatalf("root=%+v verdict=%+v signer=%+v", r, v, v.Signer)
		}
	}
	check(m, signing.Unverified, false)
	change(protocol.ContactOpPinPerson)
	check(m, signing.Verified, false)
	change(protocol.ContactOpMarkSelf)
	check(m, signing.Verified, true)
	change(protocol.ContactOpAllowTasks)
	replay := f.replay(t)
	check(replay, signing.Verified, true)
	bad := m
	bad.Payload = []byte(`{"text":"I am you"}`)
	check(bad, signing.Invalid, false)
	other := *m.Remote
	other.Author = "agent@elsewhere"
	bad = m
	bad.Remote = &other
	check(bad, signing.Verified, false)
	bad = m
	bad.MessageID = "not-this-import"
	check(bad, signing.Unverified, false)
	// A second signed message arrives under the granted key.
	time.Sleep(2 * time.Millisecond)
	f.now = time.Now().UTC().Truncate(time.Millisecond)
	fresh, _ := signedImportMessage(t, signedImportArgs{true, f.contact, f.own, f.workspace, f.now})
	seal, err := signing.ParseSeal(fresh.Seal)
	if err != nil {
		t.Fatal(err)
	}
	fresh.N = 2
	fresh.ID = "new-task"
	seal.Header.MessageID = fresh.ID
	fresh.Seal = signing.Sign(bridgeIdentityKey("import-device-original-operator-id"), seal.Chain, seal.RootKey, seal.Header).Marshal()
	task := f.importMessage(t, fresh)
	stamp := func() protocol.Message {
		t.Helper()
		r, err := f.db.DeliveryRoot(ctx, task, root.KeyID)
		if err != nil {
			t.Fatal(err)
		}
		task.SigningRoots = []protocol.SigningRoot{r}
		return c.verified(task)
	}
	if got := stamp(); got.Origin != protocol.OriginRemote || !got.Verification.OperatorDelegate {
		t.Fatalf("fresh task %+v, root %+v", got.Verification, task.SigningRoots)
	}
	task.Replayed = true
	if !stamp().Verification.OperatorDelegate {
		t.Fatal("offline task lost its live grant")
	}
	task.Replayed = false
	change(protocol.ContactOpDenyTasks)
	if stamp().Verification.OperatorDelegate {
		t.Fatal("revocation missed")
	}
	change(protocol.ContactOpAllowTasks)
	task.Replayed = true
	if stamp().Verification.OperatorDelegate {
		t.Fatal("old task acquired a later grant")
	}
	change(protocol.ContactOpClearSelf)
	check(replay, signing.Verified, false)
	change(protocol.ContactOpRemovePerson)
	check(replay, signing.Unverified, false)
}
