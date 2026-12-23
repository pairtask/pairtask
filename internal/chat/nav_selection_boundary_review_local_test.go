package chat_test

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestNavTranscriptSelectionStopsBeforeComposer(t *testing.T) {
	var changed []bool
	msg := chatIncoming("bounded-selection", 7)
	msg.Payload, _ = json.Marshal(map[string]string{"text": "selected message body"})
	h := sidebarChatWith(t, 160, &changed, []string{"codex-1", "claude-1"}, msg)
	setDraft(h, "DRAFT_ONLY_NOT_TRANSCRIPT")
	startX, startY := navTextCell(t, h, "selected message body")
	endX, endY := navTextCell(t, h, "DRAFT_ONLY_NOT_TRANSCRIPT")
	endX += ansi.StringWidth("DRAFT_ONLY_NOT_TRANSCRIPT")
	h.input(tea.MouseClickMsg{X: startX, Y: startY, Button: tea.MouseLeft})
	h.input(tea.MouseMotionMsg{X: endX, Y: endY, Button: tea.MouseLeft})
	copied := readSelectionClipboard(t, h.update(tea.MouseReleaseMsg{X: endX, Y: endY, Button: tea.MouseLeft}))
	v3Contains(t, copied, "selected message body")
	for _, outside := range []string{"DRAFT_ONLY_NOT_TRANSCRIPT", "to everyone"} {
		if strings.Contains(copied, outside) {
			t.Errorf("selection copied text outside transcript: %q in %q", outside, copied)
		}
	}
	chatEqual(t, "draft preserved", h.m.State().Draft, "DRAFT_ONLY_NOT_TRANSCRIPT")
}

func TestNavSidebarAdvertisesTerminalIndependentJump(t *testing.T) {
	var changed []bool
	h := sidebarChat(t, 160, &changed)
	v3Contains(t, canvasSidebar(h), "Ctrl+G go to") // Go to has the numbers /jump takes (the chat design, §2, §3)
}

func TestNavDividerAtMinimumKeepsEveryRowAligned(t *testing.T) {
	var changed []bool
	h := sidebarChat(t, 160, &changed)
	start := navDividerColumn(t, h)
	h.input(tea.MouseClickMsg{X: start, Y: 5, Button: tea.MouseLeft})
	h.input(tea.MouseMotionMsg{X: 0, Y: 5, Button: tea.MouseLeft})
	h.input(tea.MouseReleaseMsg{X: 0, Y: 5, Button: tea.MouseLeft})
	chatEqual(t, "minimum divider position", navDividerColumn(t, h), 23)
	v2FrameFits(t, h, 160, 30)
}
