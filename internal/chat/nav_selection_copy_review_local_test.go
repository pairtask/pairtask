package chat_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func readSelectionClipboard(t *testing.T, cmd tea.Cmd) string {
	t.Helper()
	if cmd == nil {
		t.Fatal("mouse release did not produce a clipboard command")
	}
	msg := cmd()
	chatEqual(t, "clipboard command type", reflect.TypeOf(msg), reflect.TypeOf(tea.SetClipboard("")()))
	return fmt.Sprint(msg)
}

func TestNavTranscriptDragCopiesOnlyChatCells(t *testing.T) {
	for _, crossing := range []bool{true, false} {
		t.Run(fmt.Sprintf("cross-divider=%t", crossing), func(t *testing.T) {
			var changed []bool
			msg := chatIncoming("selected", 7)
			msg.Payload, _ = json.Marshal(map[string]string{"text": "alpha selection first\nbeta selection second"})
			h := sidebarChatWith(t, 160, &changed, []string{"codex-1", "claude-1"}, msg)
			startX, startY := navTextCell(t, h, "alpha selection first")
			endX, endY := navTextCell(t, h, "beta selection second")
			endX += ansi.StringWidth("beta selection second")
			want := "alpha selection first\nbeta selection second"
			if crossing {
				endX = 2
				want = "alpha selection first"
			}
			h.input(tea.MouseClickMsg{X: startX, Y: startY, Button: tea.MouseLeft})
			h.input(tea.MouseMotionMsg{X: endX, Y: endY, Button: tea.MouseLeft})
			copied := readSelectionClipboard(t, h.update(tea.MouseReleaseMsg{X: endX, Y: endY, Button: tea.MouseLeft}))
			lines := strings.Split(strings.TrimSpace(copied), "\n")
			for i := range lines {
				lines[i] = strings.TrimSpace(lines[i])
			}
			chatEqual(t, "clipboard contains only selected transcript", strings.Join(lines, "\n"), want)
		})
	}
}
