package chat_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The room view's gutter (#673): a message that waits for your ack has a
// yellow bar before each of its lines; acknowledged and sent ones don't.
const gutterBar = "▌"

// guttered reports whether a transcript row carries the bar.
func guttered(row string) bool {
	return strings.HasPrefix(strings.TrimLeft(ansi.Strip(row), " "), gutterBar)
}

// ungutter is a row with its bar blanked: chrome, not the message's text.
func ungutter(row string) string {
	if !guttered(row) {
		return row
	}
	return strings.Replace(row, gutterBar, " ", 1)
}

// gutterRow is the first transcript row with the bar, styles kept.
func gutterRow(t *testing.T, h *chatHarness) string {
	t.Helper()
	for _, row := range strings.Split(h.m.View().Content, "\n") {
		if guttered(ansi.Strip(row)) {
			return row
		}
	}
	t.Fatalf("no ack bar in %q", ansi.Strip(h.m.View().Content))
	return ""
}

// bodyRowIndex is the index of the frame's row that reads want once its
// bar is blanked; -1 when none does.
func bodyRowIndex(h *chatHarness, want string) int {
	return slices.IndexFunc(strings.Split(ansi.Strip(h.m.View().Content), "\n"), func(row string) bool { return ungutter(row) == want })
}

// unbarred is plain frame text without the bars.
func unbarred(plain string) string { return strings.ReplaceAll(plain, gutterBar, " ") }
