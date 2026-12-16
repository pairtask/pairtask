package chat

import (
	"github.com/pairtask/pairtask/internal/protocol"
	"testing"
)

func TestOldPrivateDraftNeverWidensOnEnter(t *testing.T) {
	m := sharedReviewModel()
	withoutEveryone(m)
	m.compose.editor.SetValue("just between us")
	m.afterEdit()
	m.session.Capabilities = protocol.SessionCapabilities
	for press := 1; press <= 2; press++ {
		m.enter()
		if op := m.contacts.send; op != nil {
			if len(op.msg.ContactTo) > 0 || op.msg.ContactOperator {
				t.Fatalf("Enter %d widened private draft to %v", press, op.msg.ContactTo)
			}
			return
		}
	}
}

func TestPrivateDraftNeverChangesPairing(t *testing.T) {
	m := sharedReviewModel()
	m.switchDraft(true)
	m.compose.editor.SetValue("for original pairing")
	m.afterEdit()
	m.pairing.snapshot.Contacts[0].PairingEpoch++
	m.enter()
	if op := m.contacts.send; op != nil && op.msg.ContactEpoch != 3 {
		t.Fatalf("sent private draft under new or implicit epoch %d", op.msg.ContactEpoch)
	}
}
