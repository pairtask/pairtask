package chat

import "testing"

func TestPrivateRetryStaysWithOriginalPairing(t *testing.T) {
	m := sharedReviewModel()
	m.switchDraft(true)
	m.compose.editor.SetValue("only old pairing")
	m.afterEdit()
	m.enter()
	op := m.contacts.send
	if op == nil {
		t.Fatal(m.status)
	}
	op.unknown = true
	m.pairing.snapshot.Contacts[0].PairingEpoch++
	if m.resendContactSend() != nil && op.msg.ContactEpoch != 3 {
		t.Fatalf("private retry scheduled after pairing changed with epoch %d", op.msg.ContactEpoch)
	}
}
