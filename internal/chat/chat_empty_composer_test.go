package chat_test

import (
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// An empty draft: the cursor block sits on an empty cell, then a space,
// then the whole placeholder (the chat design of 2026-12-23, §3b). The
// block used to cover its first letter: "essage #pairtask-dev".
func TestChatEmptyComposerKeepsThePlaceholderWhole(t *testing.T) {
	h := v3DisplayHarness(t, false)
	row := composerRow(t, h, "Message everyone")
	plain := ansi.Strip(row)
	v3Contains(t, plain, "›   Message everyone · @ for one agent")
	at := strings.Index(plain, "›") + len("› ")
	cells := []rune(plain[at:])
	chatEqual(t, "the cursor's cell is empty", string(cells[0]), " ")
	chatEqual(t, "the cursor is drawn on that cell", v3StyleAt(t, row, "Message").Attrs&uv.AttrReverse != 0, false)
	chatEqual(t, "nothing but spaces stands in for the cursor's cell", strings.ContainsRune(h.m.View().Content, '⠀'), false)
	v2Type(h, "h")
	typed := ansi.Strip(h.m.View().Content)
	chatEqual(t, "the placeholder goes at the first character", strings.Contains(typed, "Message everyone"), false)
	v3Contains(t, typed, "› h")
}

func composerRow(t *testing.T, h *chatHarness, needle string) string {
	t.Helper()
	for _, row := range strings.Split(h.m.View().Content, "\n") {
		if plain := ansi.Strip(row); strings.Contains(plain, "›") && strings.Contains(plain, needle) {
			return row
		}
	}
	t.Fatalf("no composer row with %q", needle)
	return ""
}
