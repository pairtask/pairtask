package hub

import (
	"context"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestPersonKeysOperatorControls(t *testing.T) {
	h, contact := remoteHubFixture(t)
	_, _, key := seedPendingContactPerson(t, h, contact)
	m := protocol.Message{Type: protocol.TypeOperatorContact, ContactKey: contact, ContactOp: protocol.ContactOpPersonKeys, MessageID: "keys-list", ProtocolVersion: protocol.SealVersion}
	call := func() protocol.Message { return h.operatorContact(context.Background(), nil, operatorRequest{msg: m}) }
	page := requireSignedContactPage(t, call())
	if onlyPersonKey(t, page).KeyID != key {
		t.Fatalf("missing key %+v", page)
	}
	m.ContactText = key
	m.ContactEpoch = page.PersonKeys.Pairing
	m.ContactOp = protocol.ContactOpAllowTasks
	if out := call(); out.Type != protocol.TypeError {
		t.Fatal("unaccepted task delegation")
	}
	for _, op := range []string{protocol.ContactOpPinPerson, protocol.ContactOpMarkSelf, protocol.ContactOpAllowTasks, protocol.ContactOpDenyTasks, protocol.ContactOpClearSelf, protocol.ContactOpRemovePerson} {
		m.ContactOp, m.MessageID = op, op
		p := requireSignedContactPage(t, call())
		if onlyPersonKey(t, p).Tasks != (op == protocol.ContactOpAllowTasks) {
			t.Fatal(op, p.PersonKeys)
		}
	}
}

func onlyPersonKey(t *testing.T, p *protocol.ContactMessagePage) protocol.PersonKey {
	t.Helper()
	if p.PersonKeys == nil || len(p.PersonKeys.Keys) != 1 {
		t.Fatalf("expected one key: %+v", p.PersonKeys)
	}
	return p.PersonKeys.Keys[0]
}
