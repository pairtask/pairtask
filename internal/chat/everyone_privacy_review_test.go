package chat

import (
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func sharedReviewModel() *Model {
	m := hostedModel()
	m.conv.selected = contactKey(homeKey)
	m.contacts.thread(homeKey).takeDirectory([]string{"worker"})
	return m
}

func withoutEveryone(m *Model) {
	m.session.Capabilities = slices.DeleteFunc(slices.Clone(m.session.Capabilities), func(s string) bool { return s == protocol.CapabilityContactEveryone })
}

func TestSharedRetryAfterBrokerDowngrade(t *testing.T) {
	m := sharedReviewModel()
	m.compose.editor.SetValue("hello")
	m.enter()
	op := m.contacts.send
	if op == nil || !op.msg.ContactOperator {
		t.Fatal("setup: no shared send", m.status)
	}
	op.unknown = true
	withoutEveryone(m)
	if m.resendContactSend() != nil || !op.unknown {
		t.Fatal("retried everyone to a broker that ignores contact_operator")
	}
}

func TestLegacyOperatorDraftStaysPrivate(t *testing.T) {
	m := sharedReviewModel()
	withoutEveryone(m)
	m.compose.editor.SetValue("for the operator alone")
	m.afterEdit()
	m.session.Capabilities = protocol.SessionCapabilities
	m.enter()
	if op := m.contacts.send; op != nil && len(op.msg.ContactTo) > 0 {
		t.Fatal("upgraded broker widened a private draft")
	}
}

func TestPrivateCardExcludesHomeCopies(t *testing.T) {
	m := sharedReviewModel()
	v := protocol.ContactMessageView{Direction: "out", Here: []string{"worker"}}
	if m.privateRow(v) {
		t.Fatal("labeled a message copied to a local agent private")
	}
}

func TestParkedPrivateDraftSurvivesEviction(t *testing.T) {
	m := sharedReviewModel()
	m.switchDraft(true)
	m.compose.editor.SetValue("unsent private note")
	m.switchDraft(false)
	v := view{compose: m.compose}
	if !v.protected() {
		t.Fatal("saved view with parked private draft can be evicted")
	}
}

func TestSharedResultCannotClearPrivateText(t *testing.T) {
	m := sharedReviewModel()
	m.compose.editor.SetValue("same")
	m.enter()
	op := m.contacts.send
	if op == nil {
		t.Fatal(m.status)
	}
	m.switchDraft(true)
	m.compose.editor.SetValue("same")
	m.contactSendResult(pendingRequest{ids: []string{homeKey, op.msg.MessageID}}, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactMessage: &protocol.ContactMessageView{ID: op.msg.MessageID, Direction: "out"}})
	if m.compose.draftEmpty() {
		t.Fatal("shared send cleared private draft")
	}
}
