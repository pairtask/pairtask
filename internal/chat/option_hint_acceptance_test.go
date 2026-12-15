package chat_test

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/chat"
)

// On a Mac whose terminal types a character for Option+N, the chat says
// once what happened and how to get Alt+N; the character is typed as
// always.
func TestOptionDigitInAnEmptyDraftSaysHowToGetAltN(t *testing.T) {
	h := newChatHarness(t, chat.Bounds{})
	h.baseline()
	v2Type(h, "£")
	status := h.m.State().Status
	for _, want := range []string{"Option+3", "/jump 3", "Use Option as Meta key"} {
		if !strings.Contains(status, want) {
			t.Fatalf("status lacks %q: %q", want, status)
		}
	}
	if got := h.m.State().Draft; got != "£" {
		t.Fatalf("the character wasn't typed: %q", got)
	}
}

// It is said once a session, and never in the middle of a text.
func TestOptionHintIsSaidOnceAndOnlyInAnEmptyDraft(t *testing.T) {
	h := newChatHarness(t, chat.Bounds{})
	h.baseline()
	v2Type(h, "cost: 5£")
	if strings.Contains(h.m.State().Status, "Option+") {
		t.Fatalf("hinted in the middle of a text: %q", h.m.State().Status)
	}
	fresh := newChatHarness(t, chat.Bounds{})
	fresh.baseline()
	v2Type(fresh, "¡")
	if !strings.Contains(fresh.m.State().Status, "Option+1") {
		t.Fatalf("no hint: %q", fresh.m.State().Status)
	}
	v2Command(fresh, "/jump 1")
	v2Type(fresh, "™")
	if strings.Contains(fresh.m.State().Status, "Option+2") {
		t.Fatalf("hinted twice: %q", fresh.m.State().Status)
	}
}
