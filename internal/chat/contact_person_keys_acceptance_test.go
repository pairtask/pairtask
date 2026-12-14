package chat_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

var mineKey = "sha256:" + strings.Repeat("d", 64)

// personKeyHarness opens a paired tab whose page lists keys.
func personKeyHarness(t *testing.T, keys ...protocol.PersonKey) (*chatHarness, string) {
	t.Helper()
	contact := "sha256:" + strings.Repeat("a", 64)
	h := contactChatHarness(t, contactChatRow(contact, "Peer", true))
	h.input(chatKey(tea.KeyTab, 0))
	req := h.take(protocol.TypeOperatorContact)
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorContactResult,
		ContactPage: &protocol.ContactMessagePage{Contact: contact, OwnIdentity: "sha256:" + strings.Repeat("b", 64),
			PersonKeys: &protocol.PersonKeys{Contact: contact, Pairing: 7, Keys: keys}}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	return h, contact
}

func screenOf(h *chatHarness) string { return ansi.Strip(h.m.View().Content) }

// /pair mine names the only accepted key, exactly, under the pairing it
// was listed in, and the answer's keys show on the card.
func TestPairMineMarksTheAcceptedKeyAsListed(t *testing.T) {
	h, contact := personKeyHarness(t, protocol.PersonKey{KeyID: mineKey, Accepted: true})
	if !strings.Contains(screenOf(h), "/pair mine if this machine is yours") {
		t.Fatalf("card lacks the accepted key's hint:\n%s", screenOf(h))
	}
	v2Command(h, "/pair mine")
	req := h.take(protocol.TypeOperatorContact)
	if req.ContactOp != protocol.ContactOpMarkSelf || req.ContactKey != contact || req.ContactEpoch != 7 || req.ContactText != mineKey {
		t.Fatalf("mine sent %+v", req)
	}
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactOp: protocol.ContactOpMarkSelf,
		ContactPage: &protocol.ContactMessagePage{Contact: contact, PersonKeys: &protocol.PersonKeys{Contact: contact, Pairing: 7,
			Keys: []protocol.PersonKey{{KeyID: mineKey, Accepted: true, Self: true}}}}})
	assertApprovalRefresh(t, h, contact)
	if !strings.Contains(screenOf(h), "is yours") {
		t.Fatalf("card doesn't say the key is yours:\n%s", screenOf(h))
	}
}

// Nothing is sent for a key the change can't apply to.
func TestPersonKeyChangesRefuseKeysTheyDoNotApplyTo(t *testing.T) {
	h, _ := personKeyHarness(t, protocol.PersonKey{KeyID: mineKey})
	for _, line := range []string{"/pair mine", "/pair tasks on", "/pair not-mine", "/pair remove-key"} {
		v2Command(h, line)
		if h.m.State().InFlight != 0 {
			t.Fatalf("%s sent a request for an unaccepted key", line)
		}
	}
	if !strings.Contains(h.m.State().Status, "/pair accept-key first") && !strings.Contains(h.m.State().Status, "no accepted key") {
		t.Fatalf("status: %q", h.m.State().Status)
	}
}

// Tasks go on only for a key marked as yours, named exactly.
func TestPairTasksOnNamesTheKeyMarkedAsYours(t *testing.T) {
	h, contact := personKeyHarness(t, protocol.PersonKey{KeyID: mineKey, Accepted: true, Self: true})
	v2Command(h, "/pair tasks on")
	req := h.take(protocol.TypeOperatorContact)
	if req.ContactOp != protocol.ContactOpAllowTasks || req.ContactKey != contact || req.ContactEpoch != 7 || req.ContactText != mineKey {
		t.Fatalf("tasks on sent %+v", req)
	}
}

// A refused change says why and reads the keys again.
func TestARefusedPersonKeyChangeSaysWhyAndRereads(t *testing.T) {
	h, contact := personKeyHarness(t, protocol.PersonKey{KeyID: mineKey, Accepted: true})
	v2Command(h, "/pair mine")
	req := h.take(protocol.TypeOperatorContact)
	h.reply(req, protocol.Message{Type: protocol.TypeError, Code: protocol.ErrContactRefused, Detail: "pairing or person key state changed, refresh before continuing"})
	refresh := h.take(protocol.TypeOperatorContact)
	if refresh.ContactOp != protocol.ContactOpList || refresh.ContactKey != contact {
		t.Fatalf("no reread after refusal: %+v", refresh)
	}
	if !strings.Contains(h.m.State().Status, "refused") {
		t.Fatalf("status: %q", h.m.State().Status)
	}
}
