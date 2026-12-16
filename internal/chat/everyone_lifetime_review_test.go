package chat

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestLegacyNoteSurvivesFirstEdit(t *testing.T) {
	m := sharedReviewModel()
	withoutEveryone(m)
	m.compose.editor.SetValue("just between us")
	m.afterEdit()
	m.session.Capabilities = protocol.SessionCapabilities
	m.compose.editor.SetValue("just between us!")
	m.afterEdit()
	m.enter()
	if op := m.contacts.send; op != nil && len(op.msg.ContactTo) != 0 {
		t.Fatal("punctuation widened old operator-only note")
	}
}

func TestPrivatePairingChangeWhileParked(t *testing.T) {
	m := sharedReviewModel()
	m.switchDraft(true)
	m.compose.editor.SetValue("only the original pairing")
	m.afterEdit()
	m.switchDraft(false)
	m.pairing.snapshot.Contacts[0].PairingEpoch++
	m.compose.editor.SetValue("new shared note")
	m.afterEdit()
	m.enter()
	if op := m.contacts.send; op != nil {
		m.contactSendResult(pendingRequest{ids: []string{homeKey, op.msg.MessageID}}, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactMessage: &protocol.ContactMessageView{ID: op.msg.MessageID, Direction: "out"}})
	}
	m.switchDraft(true)
	m.enter()
	if op := m.contacts.send; op != nil && op.msg.ContactEpoch != 3 {
		t.Fatalf("shared Enter rebound parked private note to epoch %d", op.msg.ContactEpoch)
	}
}

func TestPrivatePairingChangeRepeatedEnter(t *testing.T) {
	m := sharedReviewModel()
	m.switchDraft(true)
	m.compose.editor.SetValue("only the original pairing")
	m.afterEdit()
	m.pairing.snapshot.Contacts[0].PairingEpoch++
	m.enter()
	m.enter()
	if op := m.contacts.send; op != nil && op.msg.ContactEpoch != 3 {
		t.Fatalf("old private note sent with implicit or new pairing %d", op.msg.ContactEpoch)
	}
}
