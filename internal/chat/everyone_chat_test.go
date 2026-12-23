package chat

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/pairtask/pairtask/internal/protocol"
)

// An untagged shared draft goes to their operator and every agent they
// share; a tag stays in the text and narrows nothing.
func TestEveryoneDraftReachesOperatorAndAgents(t *testing.T) {
	m := sharedReviewModel()
	m.contacts.thread(homeKey).takeDirectory([]string{"worker", "reviewer"})
	m.compose.editor.SetValue("@worker please rerun")
	m.afterEdit()
	m.enter()
	op := m.contacts.send
	if op == nil {
		t.Fatal("not sent:", m.status)
	}
	if !op.msg.ContactOperator || !slices.Equal(op.msg.ContactTo, []string{"reviewer", "worker"}) {
		t.Fatalf("audience %v operator %v", op.msg.ContactTo, op.msg.ContactOperator)
	}
	if op.msg.ContactText != "@worker please rerun" {
		t.Fatalf("text %q", op.msg.ContactText)
	}
}

// With nothing shared, a shared draft goes to their operator alone; with
// the shares unknown it waits.
func TestEveryoneDraftWithoutAgents(t *testing.T) {
	m := sharedReviewModel()
	m.contacts.thread(homeKey).takeDirectory(nil)
	op := typedSend(m, "hello")
	if op == nil || len(op.msg.ContactTo) != 0 {
		t.Fatalf("send %+v, %s", op, m.status)
	}
	if op.msg.ContactOperator {
		t.Fatal("operator flag without agents")
	}
	unknown := sharedReviewModel()
	unknown.contacts.thread(homeKey).dirKnown = false
	if typedSend(unknown, "hello") != nil {
		t.Fatal("sent before the shares were known")
	}
	if !strings.Contains(unknown.status, "waiting to hear") {
		t.Fatalf("status %q", unknown.status)
	}
}

// typedSend types draft, presses Enter and answers the send it made, if any.
func typedSend(m *Model, draft string) *contactOp {
	m.compose.editor.SetValue(draft)
	m.afterEdit()
	m.enter()
	return m.contacts.send
}

// The picker's private row turns the draft private: its own text, to their
// operator alone; Esc brings the shared draft back untouched.
func TestPrivateRowSwitchesDrafts(t *testing.T) {
	m := sharedReviewModel()
	m.compose.editor.SetValue("shared words @")
	m.afterEdit()
	if got := m.mentionCandidates(""); len(got) == 0 || got[0] != pickPrivate {
		t.Fatalf("picker starts %v", got)
	}
	m.complete(pickPrivate)
	expectDraft(t, m, true, "")
	m.compose.editor.SetValue("just us")
	m.afterEdit()
	if hint := plainSegments(m.recipientSegments(m.conv.selected)); !strings.Contains(hint, "Private") {
		t.Fatalf("hint %q", hint)
	}
	m.escape()
	expectDraft(t, m, false, "shared words ")
	m.complete(pickPrivate)
	expectDraft(t, m, true, "just us")
	m.enter()
	expectPrivateSend(t, m, "just us")
}

// expectDraft: the tab shows the private draft or the shared one, holding text.
func expectDraft(t *testing.T, m *Model, private bool, text string) {
	t.Helper()
	if m.privateOn() != private {
		t.Fatalf("private %v, want %v", m.privateOn(), private)
	}
	if got := m.compose.editor.Value(); got != text {
		t.Fatalf("draft %q, want %q", got, text)
	}
}

// expectPrivateSend: the send in flight is text to their operator alone.
func expectPrivateSend(t *testing.T, m *Model, text string) {
	t.Helper()
	op := m.contacts.send
	if op == nil {
		t.Fatal("not sent:", m.status)
	}
	if len(op.msg.ContactTo) != 0 || op.msg.ContactOperator {
		t.Fatalf("private send to %v, operator %v", op.msg.ContactTo, op.msg.ContactOperator)
	}
	if op.msg.ContactText != text {
		t.Fatalf("text %q", op.msg.ContactText)
	}
}

// A private message is a card: an orange bracket, the head as its title,
// the time and state at its foot; a message to everyone names everyone.
func TestPrivateCardAndEveryoneHead(t *testing.T) {
	m := sharedReviewModel()
	c, ok := m.contact(homeKey)
	if !ok {
		t.Fatal("no contact")
	}
	at := time.Date(2026, 12, 16, 9, 13, 0, 0, time.Local)
	private := protocol.ContactMessageView{ID: "p", Direction: "out", State: "delivered", Text: "Can we talk about the deadline?", CreatedAt: at}
	checkPrivateCard(t, rowTexts(m.messageLines(c, private, m.contacts.thread(homeKey))))
	shared := protocol.ContactMessageView{ID: "s", Direction: "out", State: "delivered", Text: "all hands", CreatedAt: at, To: []string{"worker"}, ToOperator: true}
	head := ansi.Strip(rowTexts(m.messageLines(c, shared, m.contacts.thread(homeKey)))[0])
	// To everyone on the machine is everyone in its tab: the header names
	// no recipient (the chat design, §5), and it is no private card.
	if !strings.Contains(head, "you  ") || strings.Contains(head, "→") || strings.HasPrefix(head, "┌") {
		t.Fatalf("shared head %q", head)
	}
}

func checkPrivateCard(t *testing.T, lines []string) {
	t.Helper()
	if len(lines) < 3 {
		t.Fatalf("card %q", lines)
	}
	first, last := ansi.Strip(lines[0]), ansi.Strip(lines[len(lines)-1])
	if !strings.HasPrefix(first, "┌ Private 🔒 · You → their operator @ ") || !strings.HasPrefix(last, "└ 09:13 · ") {
		t.Fatalf("card head %q foot %q", first, last)
	}
	if !strings.Contains(ansi.Strip(strings.Join(lines, "\n")), "│ Can we talk about the deadline?") {
		t.Fatalf("card body %q", lines)
	}
}
