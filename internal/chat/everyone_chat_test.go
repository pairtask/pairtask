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
	m.compose.editor.SetValue("hello")
	m.afterEdit()
	m.enter()
	if op := m.contacts.send; op == nil || len(op.msg.ContactTo) != 0 || op.msg.ContactOperator {
		t.Fatalf("send %+v, %s", op, m.status)
	}
	unknown := sharedReviewModel()
	unknown.contacts.thread(homeKey).dirKnown = false
	unknown.compose.editor.SetValue("hello")
	unknown.afterEdit()
	unknown.enter()
	if unknown.contacts.send != nil || !strings.Contains(unknown.status, "waiting to hear") {
		t.Fatalf("sent before the shares were known: %s", unknown.status)
	}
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
	if !m.privateOn() || m.compose.editor.Value() != "" {
		t.Fatalf("private %v, draft %q", m.privateOn(), m.compose.editor.Value())
	}
	m.compose.editor.SetValue("just us")
	m.afterEdit()
	if hint := plainSegments(m.recipientSegments(m.conv.selected)); !strings.Contains(hint, "Private") {
		t.Fatalf("hint %q", hint)
	}
	m.escape()
	if m.privateOn() || m.compose.editor.Value() != "shared words " {
		t.Fatalf("back: private %v, draft %q", m.privateOn(), m.compose.editor.Value())
	}
	m.complete(pickPrivate)
	if m.compose.editor.Value() != "just us" {
		t.Fatalf("private draft lost: %q", m.compose.editor.Value())
	}
	m.enter()
	if op := m.contacts.send; op == nil || len(op.msg.ContactTo) != 0 || op.msg.ContactOperator || op.msg.ContactText != "just us" {
		t.Fatalf("private send %+v, %s", op, m.status)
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
	lines := rowTexts(m.messageLines(c, private, m.contacts.thread(homeKey)))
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
	shared := protocol.ContactMessageView{ID: "s", Direction: "out", State: "delivered", Text: "all hands", CreatedAt: at, To: []string{"worker"}, ToOperator: true}
	head := ansi.Strip(rowTexts(m.messageLines(c, shared, m.contacts.thread(homeKey)))[0])
	if !strings.Contains(head, "everyone on ") || strings.HasPrefix(head, "┌") {
		t.Fatalf("shared head %q", head)
	}
}
