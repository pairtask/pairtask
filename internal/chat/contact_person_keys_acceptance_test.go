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
	checkKeyChange(t, req, protocol.ContactOpMarkSelf, contact)
	marked := &protocol.PersonKeys{Contact: contact, Pairing: 7, Keys: []protocol.PersonKey{{KeyID: mineKey, Accepted: true, Self: true}}}
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactOp: protocol.ContactOpMarkSelf,
		ContactPage: &protocol.ContactMessagePage{Contact: contact, PersonKeys: marked}})
	refresh := h.take(protocol.TypeOperatorContact)
	if refresh.ContactOp != protocol.ContactOpList || refresh.ContactKey != contact {
		t.Fatalf("no reread after the change: %+v", refresh)
	}
	h.reply(refresh, protocol.Message{Type: protocol.TypeOperatorContactResult,
		ContactPage: &protocol.ContactMessagePage{Contact: contact, PersonKeys: marked}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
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
	checkKeyChange(t, req, protocol.ContactOpAllowTasks, contact)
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

// checkKeyChange: req is op on mineKey of contact, under pairing 7.
func checkKeyChange(t *testing.T, req protocol.Message, op, contact string) {
	t.Helper()
	got := []any{req.ContactOp, req.ContactKey, req.ContactEpoch, req.ContactText}
	want := []any{op, contact, int64(7), mineKey}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sent %v, want %v", got, want)
		}
	}
}

// A machine the space binds to you: tasks on points at trust; trust needs
// the key typed in full and sends it as listed.
func TestPairTasksTrustNamesTheKeyOfAMachineTheSpaceBindsToYou(t *testing.T) {
	h, contact := personKeyHarness(t, protocol.PersonKey{KeyID: mineKey, PairbookSelf: true})
	if !strings.Contains(screenOf(h), "the space says this machine is yours") {
		t.Fatalf("card:\n%s", screenOf(h))
	}
	v2Command(h, "/pair tasks on")
	if h.m.State().InFlight != 0 || !strings.Contains(h.m.State().Status, "/pair tasks trust KEY") {
		t.Fatalf("tasks on: in flight %d, status %q", h.m.State().InFlight, h.m.State().Status)
	}
	v2Command(h, "/pair tasks trust")
	if h.m.State().InFlight != 0 || !strings.Contains(h.m.State().Status, "name the key in full") {
		t.Fatalf("trust without a key: %q", h.m.State().Status)
	}
	v2Command(h, "/pair tasks trust "+mineKey)
	checkKeyChange(t, h.take(protocol.TypeOperatorContact), protocol.ContactOpAllowPairbookTasks, contact)
}

// A paused grant says so on the card and can still be turned off.
func TestAPausedGrantSaysSoAndTurnsOff(t *testing.T) {
	h, contact := personKeyHarness(t, protocol.PersonKey{KeyID: mineKey, Accepted: true, Tasks: true, TasksPaused: true})
	if !strings.Contains(screenOf(h), "tasks paused") {
		t.Fatalf("card:\n%s", screenOf(h))
	}
	v2Command(h, "/pair tasks off")
	checkKeyChange(t, h.take(protocol.TypeOperatorContact), protocol.ContactOpDenyTasks, contact)
}

// A mark during a pause says first what it means, and takes the key in
// full as the confirmation (desktop#260).
func TestMarkingAPausedKeyNamesItInFull(t *testing.T) {
	h, contact := personKeyHarness(t, protocol.PersonKey{KeyID: mineKey, Accepted: true, Tasks: true, TasksPaused: true})
	v2Command(h, "/pair mine")
	if h.m.State().InFlight != 0 || !strings.Contains(h.m.State().Status, "no longer depends on the space's member list") {
		t.Fatalf("mine without a key: in flight %d, status %q", h.m.State().InFlight, h.m.State().Status)
	}
	v2Command(h, "/pair mine "+mineKey)
	checkKeyChange(t, h.take(protocol.TypeOperatorContact), protocol.ContactOpMarkSelf, contact)
}

// Paused in one space while another's current list says the machine is
// yours: the card offers only what the broker would take.
func TestAPausedKeyOfTwoSpacesOffersTheSwitch(t *testing.T) {
	h, _ := personKeyHarness(t, protocol.PersonKey{KeyID: mineKey, Accepted: true, PairbookSelf: true, Tasks: true, TasksPaused: true})
	card := strings.Join(strings.Fields(screenOf(h)), " ")
	if strings.Contains(card, "/pair mine") || !strings.Contains(card, "/pair tasks off") {
		t.Fatalf("card:\n%s", screenOf(h))
	}
	v2Command(h, "/pair mine "+mineKey)
	if h.m.State().InFlight != 0 {
		t.Fatalf("mine was sent; status %q", h.m.State().Status)
	}
}

// sendsNothing: each line, typed and entered once, sends no request.
func sendsNothing(t *testing.T, lines ...string) {
	t.Helper()
	for _, line := range lines {
		h, _ := personKeyHarness(t, protocol.PersonKey{KeyID: mineKey, PairbookSelf: true})
		v2Command(h, line)
		if h.m.State().InFlight != 0 {
			t.Errorf("%q sent a request; status %q", line, h.m.State().Status)
		}
	}
}

// A partial, empty, doubled or overlong key sends nothing.
func TestPairTasksTrustRefusesAnyButTheWholeKey(t *testing.T) {
	for _, arg := range []string{"", "sha256:", "s", mineKey[:25], mineKey + " " + mineKey, mineKey + "a"} {
		sendsNothing(t, "/pair tasks trust "+arg)
	}
}

// However the words are spaced, the completing Enter sends nothing.
func TestPairTasksTrustIgnoresSpacing(t *testing.T) {
	sendsNothing(t, "/pair tasks  trust s", "/pair  tasks trust "+mineKey[:25], "/pair tasks   trust   "+mineKey[:25])
}

// Trusting a key never happens on the Enter that completed it: a completed
// key waits for a second Enter.
func TestPairTasksTrustNeedsTheWholeKeyAndASecondEnter(t *testing.T) {
	h, contact := personKeyHarness(t, protocol.PersonKey{KeyID: mineKey, PairbookSelf: true})
	v2Command(h, "/pair tasks trust "+mineKey[:25])
	if h.m.State().InFlight != 0 || !strings.Contains(h.m.State().Status, "press Enter to trust it") {
		t.Fatalf("completion ran the trust: status %q", h.m.State().Status)
	}
	if line := h.m.State().CommandLine; line == nil || !strings.Contains(line.Text, mineKey) {
		t.Fatalf("the completed key isn't on the line: %+v", line)
	}
	h.input(chatKey(tea.KeyEnter, 0))
	checkKeyChange(t, h.take(protocol.TypeOperatorContact), protocol.ContactOpAllowPairbookTasks, contact)
}
