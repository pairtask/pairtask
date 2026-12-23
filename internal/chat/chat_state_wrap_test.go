package chat_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

// A state row that wraps keeps its colour on every row (§6): a failure
// stays red past the break and a muted state stays muted, so the second
// row never reads as message text.
func TestChatStateWrapKeepsColour(t *testing.T) {
	for _, tc := range []struct {
		name, state, reason, rgb string
		to, acks                 []string
	}{
		{"red", "refused", protocol.PeerNotShared, "242;135;124", []string{"claude-code", "claude-desktop-with-a-long-name"}, []string{"claude-code"}},
		{"muted", "delivered", "", "154;159;164", []string{"claude-code", "claude-desktop-with-a-long-name", "reviewer-with-a-long-name", "builder-with-a-long-name"}, []string{"claude-code"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := protocol.ContactMessageView{ID: "wrap-" + tc.name, Cursor: 1, Direction: "out", State: tc.state, RefusalReason: tc.reason,
				To: tc.to, AgentAcks: tc.acks, Text: "WRAPSTATE body"}
			h := contactLayoutHarness(t, row)
			h.input(tea.WindowSizeMsg{Width: 64, Height: 34})
			lines := strings.Split(h.m.View().Content, "\n")
			at := -1
			for i, l := range lines {
				if strings.Contains(ansi.Strip(l), "WRAPSTATE body") {
					at = i
				}
			}
			if at < 0 {
				t.Fatal("message body not shown")
			}
			var state []string
			for _, l := range lines[at+1:] {
				if strings.TrimSpace(ansi.Strip(l)) == "" {
					break
				}
				state = append(state, l)
			}
			if len(state) < 2 {
				t.Fatalf("state didn't wrap at 64 columns: %q", state)
			}
			last := state[len(state)-1]
			if !strings.Contains(last, tc.rgb) {
				t.Errorf("wrapped state row lost its colour %s: %q", tc.rgb, last)
			}
		})
	}
}
