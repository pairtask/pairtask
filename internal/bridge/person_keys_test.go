package bridge

import (
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
	"github.com/pairtask/pairtask/internal/store"
)

type personDelivery struct {
	importedSealCase
	client *Client
	key    string
}

func (f personDelivery) change(t *testing.T, op string) {
	t.Helper()
	ctx := context.Background()
	id, err := f.db.RecordOperatorAudit(ctx, store.OperatorAudit{Action: op, Scope: f.contact, Result: store.AuditPending})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.db.PersonKeys(ctx, protocol.Message{ContactOp: op, ContactKey: f.contact, ContactEpoch: 1, ContactText: f.key}, id)
	if err != nil {
		t.Fatal(err)
	}
}

func (f personDelivery) verdict(t *testing.T, m protocol.Message) *protocol.Verification {
	t.Helper()
	r, err := f.db.DeliveryRoot(context.Background(), m, f.key)
	if err != nil {
		t.Fatal(err)
	}
	m.SigningRoots = []protocol.SigningRoot{r}
	out := f.client.verified(m)
	if out.Origin != protocol.OriginRemote {
		t.Fatal("remote origin changed")
	}
	return out.Verification
}

func (f personDelivery) checkIdentity(t *testing.T, m protocol.Message, state signing.State, self bool) {
	t.Helper()
	v := f.verdict(t, m)
	marked := v.Signer != nil && v.Signer.SamePerson != nil
	if v.OperatorDelegate {
		t.Fatal("identity alone granted task authority")
	}
	if v.State != state || marked != self {
		t.Fatalf("verdict=%+v signer=%+v", v, v.Signer)
	}
}

func TestPersonKeysLiveAndReplay(t *testing.T) {
	base := newImportedSealCase(t)
	body, root := signedImportMessage(t, signedImportArgs{true, base.contact, base.own, base.workspace, base.now})
	m := base.importMessage(t, body)
	// Simulate a connected adapter with a stale, approved welcome root.
	c := &Client{protocolVersion: protocol.Version, agentID: "alpha", ownWorkspace: base.own, roots: []protocol.SigningRoot{root}}
	f := personDelivery{base, c, root.KeyID}
	f.checkIdentity(t, m, signing.Unverified, false)
	f.change(t, protocol.ContactOpPinPerson)
	f.checkIdentity(t, m, signing.Verified, false)
	f.change(t, protocol.ContactOpMarkSelf)
	f.checkIdentity(t, m, signing.Verified, true)
	f.change(t, protocol.ContactOpAllowTasks)
	replay := f.replay(t)
	f.checkIdentity(t, replay, signing.Verified, true)
	f.checkAlterations(t, m)
	f.checkTaskGrant(t)
	f.change(t, protocol.ContactOpClearSelf)
	f.checkIdentity(t, replay, signing.Verified, false)
	f.change(t, protocol.ContactOpRemovePerson)
	f.checkIdentity(t, replay, signing.Unverified, false)
}

func (f personDelivery) checkAlterations(t *testing.T, m protocol.Message) {
	bad := m
	bad.Payload = []byte(`{"text":"I am you"}`)
	f.checkIdentity(t, bad, signing.Invalid, false)
	other := *m.Remote
	other.Author = "agent@elsewhere"
	bad = m
	bad.Remote = &other
	f.checkIdentity(t, bad, signing.Verified, false)
	bad = m
	bad.MessageID = "not-this-import"
	f.checkIdentity(t, bad, signing.Unverified, false)
}

func (f personDelivery) nextTask(t *testing.T) protocol.Message {
	t.Helper()
	// Signed headers carry milliseconds. Cross the opt-in millisecond.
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
	return f.importMessage(t, fresh)
}

func (f personDelivery) checkTaskGrant(t *testing.T) {
	task := f.nextTask(t)
	if !f.verdict(t, task).OperatorDelegate {
		t.Fatal("fresh task refused")
	}
	task.Replayed = true
	if !f.verdict(t, task).OperatorDelegate {
		t.Fatal("offline task lost its live grant")
	}
	f.change(t, protocol.ContactOpDenyTasks)
	if f.verdict(t, task).OperatorDelegate {
		t.Fatal("revocation missed")
	}
	f.change(t, protocol.ContactOpAllowTasks)
	if f.verdict(t, task).OperatorDelegate {
		t.Fatal("old task acquired a later grant")
	}
}
