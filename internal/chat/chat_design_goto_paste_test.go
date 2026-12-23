package chat_test

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestChatDesignGoToPastePreservesTheDraft(t *testing.T) {
	h := canvasNavChat(t, 80, []string{"builder", "reviewer"})
	v2Type(h, "Draft belongs to All")
	h.input(chatKey('g', tea.ModCtrl))
	h.input(tea.PasteMsg{Content: "paste belongs to the search"})
	h.input(chatKey(tea.KeyEscape, 0))
	chatEqual(t, "draft after pasting into Go to", h.m.State().Draft, "Draft belongs to All")
	chatEqual(t, "return to All after closing search", h.m.State().SelectedAll, true)
}
