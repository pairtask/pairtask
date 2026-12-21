package chat

import (
	tea "charm.land/bubbletea/v2"
	"path/filepath"
	"testing"
)

func TestPickerTerminalPasteKeepsFileAndAgentSeparate(t *testing.T) {
	dir := t.TempDir()
	simple := filepath.Join(dir, "Photo 2026 12 21.png")
	tagged := filepath.Join(dir, "notes @team")
	sendFile(t, simple)
	sendFile(t, tagged)
	for _, tc := range []struct {
		name, arg, want string
		tags            []string
	}{
		{"plain", simple, simple, nil},
		{"quoted", "'" + simple + "'", simple, nil},
		{"escaped", dir + "/Photo\\ 2026\\ 12\\ 21.png", simple, nil},
		{"agent", dir + "/Photo\\ 2026\\ 12\\ 21.png @builder", simple, []string{"builder"}},
		{"escaped at", dir + "/notes\\ @team", tagged, nil},
		{"escaped with agent", dir + "/notes\\ @team @builder", tagged, []string{"builder"}},
		{"quoted at", "'" + tagged + "'", tagged, nil},
		{"quoted with agent", "\"" + tagged + "\" @builder", tagged, []string{"builder"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newFileTyping(t)
			c.line("file send ")
			c.m.paste(tea.PasteMsg{Content: tc.arg})
			c.settle(c.m.fileChoiceReads())
			c.listOnly()
			c.settle(c.enter())
			c.sent(tc.want, tc.tags...)
		})
	}
}
