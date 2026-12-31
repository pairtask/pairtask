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

func rosterBinding(spaceID string, k ed25519.PrivateKey, id pairbook.PersonID, at time.Time) pairbook.Binding {
	pub := k.Public().(ed25519.PublicKey)
	proof := pairbook.SignOrgProof(k, pairbook.OrgProof{Space: spaceID, Workspace: pairbook.KeyID(pub), Nonce: [16]byte{4}, At: at.UnixMilli()})
	return pairbook.Binding{Kind: pairbook.KindOrg, PersonID: id, WorkspaceKey: pub, Proof: proof.Marshal()}
}

// Both accounts have the same display name, only their signed IDs differ.
func (f personDelivery) roster(t *testing.T, version uint64, same bool) (space.Pin, pairbook.Mark) {
	t.Helper()
	return f.rosterAt(t, rosterSpace, version, same)
}

func (f personDelivery) rosterAt(t *testing.T, spaceID string, version uint64, same bool) (space.Pin, pairbook.Mark) {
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
	bindings := []pairbook.Binding{rosterBinding(spaceID, bridgeIdentityKey("import-receiver-workspace"), me, at), rosterBinding(spaceID, f.workspace, other, at)}
	m := pairbook.SpaceMap{Format: pairbook.MapFormatOrg, Space: spaceID, Version: version, IssuedAt: at.UnixMilli(), ExpiresAt: at.Add(time.Hour).UnixMilli(), People: people, Bindings: bindings}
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

// "This is me" during a pause (#826) replaces what the member list
// allowed: tasks stay off, and a later list doesn't bring the old
// permission back.
func TestOwnMarkEndsAPausedSwitch(t *testing.T) {
	f, _ := rosterDelivery(t)
	f.expiredRoster(t)
	k := f.listedKey(t)
	paused := protocol.PersonKey{KeyID: k.KeyID, Accepted: true, Tasks: true, TasksPaused: true, TasksPausedSince: k.TasksPausedSince, TasksPausedSpace: rosterSpace}
	if k != paused || k.TasksPausedSince == "" {
		t.Fatalf("paused %+v, want %+v and its time", k, paused)
	}
	f.change(t, "mark_self")
	marked := protocol.PersonKey{KeyID: k.KeyID, Accepted: true, Self: true}
	if k = f.listedKey(t); k != marked {
		t.Fatalf("marked %+v, want %+v", k, marked)
	}
	waiting := f.nextTask(t)
	f.now = time.Now()
	f.roster(t, 3, true)
	f.setsTasks(t, waiting, false)
	f.change(t, "allow_tasks")
	f.setsTasks(t, waiting, false)
}

// Tasks allowed after the mark are the operator's own decision: messages
// from before it gain nothing, a list without the machine doesn't end it,
// and "not me" does.
func TestTasksAllowedAfterTheMarkAreAnOwnDecision(t *testing.T) {
	f, before := rosterDelivery(t)
	f.expiredRoster(t)
	f.change(t, "mark_self")
	f.change(t, "allow_tasks")
	fresh := f.nextTask(t)
	f.roster(t, 3, false)
	f.setsTasks(t, before, false)
	f.setsTasks(t, fresh, true)
	f.change(t, "clear_self")
	f.roster(t, 4, true)
	f.setsTasks(t, fresh, false)
	if k := f.listedKey(t); k.Self || k.Tasks {
		t.Fatalf("not me left a permission: %+v", k)
	}
}

// PausedTasks says since when, only while the permission waits.
func TestPausedTasksOnlyWhileAPermissionWaits(t *testing.T) {
	f, _ := rosterDelivery(t)
	f.expiredRoster(t)
	paused := f.pausedTasks(t)
	if len(paused) != 1 || paused[f.contact].IsZero() {
		t.Fatalf("paused %v", paused)
	}
	f.change(t, "mark_self")
	if paused = f.pausedTasks(t); len(paused) != 0 {
		t.Fatalf("still paused after the mark: %v", paused)
	}
}

func (f personDelivery) pausedTasks(t *testing.T) map[string]time.Time {
	t.Helper()
	paused, err := f.db.PausedTasks(context.Background(), time.Now())
	requireNoError(t, err)
	return paused
}

func (f personDelivery) setsTasks(t *testing.T, m protocol.Message, want bool) {
	t.Helper()
	if got := f.verdict(t, m).OperatorDelegate; got != want {
		t.Fatalf("%s may set tasks: %t, want %t", m.MessageID, got, want)
	}
}

// refuseMark: marking the key as yours is refused and changes nothing.
func (f personDelivery) refuseMark(t *testing.T) {
	t.Helper()
	before := f.listedKey(t)
	ctx := context.Background()
	id, err := f.db.RecordOperatorAudit(ctx, store.OperatorAudit{Action: "mark_self", Scope: f.contact, Result: store.AuditPending})
	requireNoError(t, err)
	_, err = f.db.PersonKeys(ctx, protocol.Message{ContactOp: "mark_self", ContactKey: f.contact, ContactEpoch: 1, ContactText: f.key}, id)
	if err != store.ErrPersonKeyChanged {
		t.Fatalf("mark while recognised: %v", err)
	}
	if got := f.listedKey(t); got != before {
		t.Fatalf("refusal changed the switch: %+v", got)
	}
}

func TestPausedWithAnotherCurrentSpace(t *testing.T) {
	const second = "9876543210abcdef0123456789abcdef"
	f, waiting := rosterDelivery(t)
	f.expiredRoster(t)
	original := f.listedKey(t)
	if !original.TasksPaused || original.PairbookSelf {
		t.Fatalf("unexpected start: %+v", original)
	}
	f.now = time.Now()
	f.rosterAt(t, second, 1, true)
	k := f.listedKey(t)
	both := original
	both.PairbookSelf = true
	if k != both || k.Permits(protocol.ContactOpMarkSelf) {
		t.Fatalf("expected the paused switch %+v recognised by a different space: %+v", both, k)
	}
	f.setsTasks(t, waiting, false)
	f.refuseMark(t)
	f.change(t, "deny_tasks")
	off := protocol.PersonKey{KeyID: k.KeyID, Accepted: true, PairbookSelf: true}
	if got := f.listedKey(t); got != off || !got.Permits(protocol.ContactOpAllowTasks) {
		t.Fatalf("after switching off: %+v", got)
	}
	f.change(t, "allow_tasks")
	f.setsTasks(t, waiting, false)
	fresh := f.nextTask(t)
	f.setsTasks(t, fresh, true)
	f.rosterAt(t, second, 2, false)
	f.setsTasks(t, fresh, false)
	off.PairbookSelf = false
	if got := f.listedKey(t); got != off {
		t.Fatalf("after removal from the new list: %+v", got)
	}
}
