package bridge

import (
	"context"
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/identity"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/internal/store"
	"github.com/pairtask/pairtask/pairbook"
)

const rosterSpace = "0123456789abcdef0123456789abcdef"

func rosterBinding(k ed25519.PrivateKey, id pairbook.PersonID, at time.Time) pairbook.Binding {
	pub := k.Public().(ed25519.PublicKey)
	proof := pairbook.SignOrgProof(k, pairbook.OrgProof{Space: rosterSpace, Workspace: pairbook.KeyID(pub), Nonce: [16]byte{4}, At: at.UnixMilli()})
	return pairbook.Binding{Kind: pairbook.KindOrg, PersonID: id, WorkspaceKey: pub, Proof: proof.Marshal()}
}

// Both accounts have the same display name, only their signed IDs differ.
func (f personDelivery) roster(t *testing.T, version uint64, same bool) (space.Pin, pairbook.Mark) {
	t.Helper()
	owner := bridgeIdentityKey("roster owner")
	pub := owner.Public().(ed25519.PublicKey)
	at := f.now.Add(-time.Minute)
	anchor := identity.Anchor{Person: pub, InitAt: at.Add(-time.Hour)}.Signed(owner)
	me, other := pairbook.PersonID{1}, pairbook.PersonID{2}
	people := []pairbook.MapPerson{
		{Lineage: pairbook.Lineage(anchor.Lineage()), Person: pub, Role: pairbook.RoleOwner, Name: "Owner", Evidence: pairbook.PersonEvidence{Anchor: anchor.Marshal()}},
		{Kind: pairbook.KindOrg, PersonID: me, Role: pairbook.RoleMember, Name: "Sam"},
		{Kind: pairbook.KindOrg, PersonID: other, Role: pairbook.RoleMember, Name: "Sam"},
	}
	if same {
		other = me
	}
	bindings := []pairbook.Binding{rosterBinding(bridgeIdentityKey("import-receiver-workspace"), me, at), rosterBinding(f.workspace, other, at)}
	m := pairbook.SpaceMap{Format: pairbook.MapFormatOrg, Space: rosterSpace, Version: version, IssuedAt: at.UnixMilli(), ExpiresAt: at.Add(time.Hour).UnixMilli(), People: people, Bindings: bindings}
	pin := space.Pin{Space: m.Space, Owner: pairbook.KeyID(pub), Base: "https://book.example", JoinedAt: at}
	requireNoError(t, f.db.PinSpace(context.Background(), pin))
	v, err := f.db.KeepSpaceMap(context.Background(), m.Space, pairbook.SignSpaceMap(owner, m), f.now)
	requireNoError(t, err)
	return pin, v.Mark
}

func rosterDelivery(t *testing.T) (personDelivery, protocol.Message) {
	t.Helper()
	base := newImportedSealCase(t)
	body, root := signedImportMessage(t, signedImportArgs{true, base.contact, base.own, base.workspace, base.now})
	c := &Client{protocolVersion: protocol.Version, agentID: "alpha", ownWorkspace: base.own}
	return personDelivery{base, c, root.KeyID}, base.importMessage(t, body)
}

func TestRosterPersonDisplayAndTaskRevocation(t *testing.T) {
	f, m := rosterDelivery(t)
	f.roster(t, 1, false)
	f.checkIdentity(t, m, signing.Unverified, false)
	f.roster(t, 2, true)
	f.checkIdentity(t, m, signing.Unverified, true)
	f.change(t, "allow_pairbook_tasks")
	f.checkIdentity(t, m, signing.Verified, true)
	f.checkAlterations(t, m)
	fresh := f.nextTask(t)
	if !f.verdict(t, fresh).OperatorDelegate {
		t.Fatal("task switch had no effect")
	}
	f.roster(t, 3, true)
	if !f.verdict(t, fresh).OperatorDelegate {
		t.Fatal("renewing the roster lost the decision")
	}
	f.roster(t, 4, false)
	f.checkIdentity(t, fresh, signing.Verified, false)
	f.roster(t, 5, true)
	f.checkIdentity(t, fresh, signing.Verified, true)
}

func TestRosterPersonSuspensionAndUnpin(t *testing.T) {
	f, m := rosterDelivery(t)
	pin, mark := f.roster(t, 1, true)
	f.change(t, "pin_person")
	f.change(t, "allow_tasks")
	fresh := f.nextTask(t)
	if !f.verdict(t, fresh).OperatorDelegate {
		t.Fatal("accepted key could not opt in")
	}
	ok, err := f.db.SuspendSpaceMap(context.Background(), pin, mark)
	requireNoError(t, err)
	if !ok {
		t.Fatal("suspension failed")
	}
	f.checkIdentity(t, fresh, signing.Verified, false)
	f.roster(t, 2, true)
	f.checkIdentity(t, fresh, signing.Verified, true)
	requireNoError(t, f.db.UnpinSpace(context.Background(), rosterSpace))
	f.checkIdentity(t, m, signing.Verified, false)
}

func (f personDelivery) listedKey(t *testing.T) protocol.PersonKey {
	t.Helper()
	v, err := f.db.PersonKeys(context.Background(), protocol.Message{ContactOp: "person_keys", ContactKey: f.contact}, 0)
	requireNoError(t, err)
	if len(v.Keys) != 1 {
		t.Fatalf("expected one observed signer: %+v", v)
	}
	return v.Keys[0]
}

func (f personDelivery) refuseSwitch(t *testing.T, epoch int64, key string) {
	t.Helper()
	ctx := context.Background()
	id, err := f.db.RecordOperatorAudit(ctx, store.OperatorAudit{Action: "allow_pairbook_tasks", Scope: f.contact, Result: store.AuditPending})
	requireNoError(t, err)
	req := protocol.Message{ContactOp: "allow_pairbook_tasks", ContactKey: f.contact, ContactEpoch: epoch, ContactText: key}
	if _, err = f.db.PersonKeys(ctx, req, id); err == nil {
		t.Fatal("unexpected task grant")
	}
}

func TestRosterPersonSwitchPinsOnlyTheSelectedCurrentKey(t *testing.T) {
	f, m := rosterDelivery(t)
	f.roster(t, 1, true)
	before := protocol.PersonKey{KeyID: f.key, PairbookSelf: true}
	if got := f.listedKey(t); got != before {
		t.Fatal(got)
	}
	f.refuseSwitch(t, 2, f.key)
	f.refuseSwitch(t, 1, f.own)
	f.checkIdentity(t, m, signing.Unverified, true)
	f.roster(t, 2, false)
	f.refuseSwitch(t, 1, f.key)
	f.checkIdentity(t, m, signing.Unverified, false)
	f.roster(t, 3, true)
	f.change(t, "allow_pairbook_tasks")
	before.Accepted, before.Tasks = true, true
	if got := f.listedKey(t); got != before {
		t.Fatal(got)
	}
	f.change(t, "deny_tasks")
	before.Tasks = false
	if got := f.listedKey(t); got != before {
		t.Fatal(got)
	}
	f.change(t, "allow_tasks")
	f.change(t, "remove_person")
	f.checkIdentity(t, m, signing.Unverified, true)
	f.change(t, "pin_person")
	if got := f.listedKey(t); got != before {
		t.Fatal(got)
	}
}

func TestRosterPersonDisplayOnlyOnValidDirectSignature(t *testing.T) {
	f, m := rosterDelivery(t)
	f.roster(t, 1, true)
	v := f.verdict(t, m)
	if v.Signer.SamePerson == nil || v.Signer.SamePerson.By != "pairbook" {
		t.Fatal("missing roster label")
	}
	relayed := *m.Remote
	relayed.Author = "someone@elsewhere"
	m.Remote = &relayed
	f.checkIdentity(t, m, signing.Unverified, false)
	m.Payload = []byte(`{"text":"different message"}`)
	f.checkIdentity(t, m, signing.Invalid, false)
}

func TestRosterPersonExpiredMapCannotAuthorize(t *testing.T) {
	f, m := rosterDelivery(t)
	f.now = f.now.Add(-2 * time.Hour)
	f.roster(t, 1, true)
	f.refuseSwitch(t, 1, f.key)
	f.checkIdentity(t, m, signing.Unverified, false)
}

// Advance the stored map to one whose validity has already elapsed on
// the receiver. No waiting on a wall clock or edits to the database.
func (f personDelivery) expiredRoster(t *testing.T) {
	t.Helper()
	f.roster(t, 1, true)
	f.change(t, "allow_pairbook_tasks")
	f.now = f.now.Add(-2 * time.Hour)
	f.roster(t, 2, true)
}

func TestRosterPersonSwitchPausesUntilFreshBinding(t *testing.T) {
	f, m := rosterDelivery(t)
	f.expiredRoster(t)
	k := f.listedKey(t)
	if !k.Tasks || !k.TasksPaused {
		t.Fatalf("expected a paused opt-in: %+v", k)
	}
	f.checkIdentity(t, m, signing.Verified, false)
	during := f.nextTask(t)
	f.checkIdentity(t, during, signing.Verified, false)
	f.now = time.Now()
	f.roster(t, 3, true)
	k = f.listedKey(t)
	if !k.Tasks || k.TasksPaused {
		t.Fatalf("expected a resumed opt-in: %+v", k)
	}
	f.checkIdentity(t, during, signing.Verified, true)
}

func TestRosterPersonRenewalOnlyRestoresAnUnrevokedSwitch(t *testing.T) {
	for _, deny := range []bool{false, true} {
		f, _ := rosterDelivery(t)
		f.expiredRoster(t)
		if deny {
			f.change(t, "deny_tasks")
		}
		f.now = time.Now()
		f.roster(t, 3, true)
		task := f.nextTask(t)
		if f.verdict(t, task).OperatorDelegate == deny {
			t.Fatalf("unexpected grant after renewal, denied=%t", deny)
		}
	}
}
