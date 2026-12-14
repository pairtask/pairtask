package store_test

import (
	"context"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestPersonKeysLifecycle(t *testing.T) {
	f := newOperatorContactFixture(t)
	ctx := context.Background()
	m := protocol.Message{ContactKey: f.contact, ContactOp: protocol.ContactOpPersonKeys}
	view, err := f.db.PersonKeys(ctx, m, 0)
	pairOK(t, err)
	if view.Pairing <= 0 || len(view.Keys) != 0 {
		t.Fatal(view)
	}
	key := "sha256:" + strings.Repeat("a", 64)
	m.ContactText = key
	m.ContactEpoch = view.Pairing
	m.ContactOp = protocol.ContactOpPinPerson
	refuse := func() {
		t.Helper()
		if _, err := f.db.PersonKeys(ctx, m, f.audit(t, contactAuditInput{m.ContactOp, t.Name()})); err == nil {
			t.Fatalf("accepted %+v", m)
		}
	}
	refuse()
	_, err = f.raw.Exec("INSERT INTO peer_person_keys VALUES (?,?,?)", f.contact, key, "2026-01-01")
	pairOK(t, err)
	m.ContactEpoch++
	refuse()
	m.ContactEpoch--
	if _, err = f.db.PersonKeys(ctx, m, 0); err == nil {
		t.Fatal("missing audit accepted")
	}
	m.ContactOp = protocol.ContactOpMarkSelf
	refuse()
	change := func(op string, accepted, self bool) {
		t.Helper()
		m.ContactOp = op
		v, err := f.db.PersonKeys(ctx, m, f.audit(t, contactAuditInput{op, t.Name()}))
		pairOK(t, err)
		if len(v.Keys) != 1 || v.Keys[0] != (protocol.PersonKey{KeyID: key, Accepted: accepted, Self: self}) {
			t.Fatal(v)
		}
		refuse()
	}
	change(protocol.ContactOpPinPerson, true, false)
	change(protocol.ContactOpMarkSelf, true, true)
	change(protocol.ContactOpClearSelf, true, false)
	change(protocol.ContactOpMarkSelf, true, true)
	change(protocol.ContactOpRemovePerson, false, false)
	change(protocol.ContactOpPinPerson, true, false)
	change(protocol.ContactOpMarkSelf, true, true)
	_, _, err = f.db.UnpairContact(ctx, unpairRequest(t, f, "unpair"))
	pairOK(t, err)
	refuse()
	var n int
	pairOK(t, f.raw.QueryRow("SELECT (SELECT count(*) FROM local_person_marks)+(SELECT count(*) FROM peer_person_keys)+(SELECT count(*) FROM signing_roots WHERE approved=1)").Scan(&n))
	if n != 0 {
		t.Fatal("unpair retained trust", n)
	}
}
