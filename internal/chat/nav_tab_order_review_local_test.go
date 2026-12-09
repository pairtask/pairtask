package chat_test

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func canvasSelectedNavKey(h *chatHarness) string {
	for _, c := range h.m.State().Conversations {
		if !c.Selected {
			continue
		}
		if c.All {
			return "All"
		}
		if c.Contact != "" {
			return c.Contact
		}
		return c.ID
	}
	return ""
}

// The operator's actual v1476 experience: the old tab ordering put local
// agents before rooms, even though the visible sidebar and strip have
// rooms first. Tab still opens conversations (not an agent address).
func TestNavTabFollowsDrawnConversationOrder(t *testing.T) {
	for _, width := range []int{160, 90} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			h := canvasNavChat(t, width, []string{"claude-1", "codex-1"})
			order := []string{"All", "#pairtask-dev", "#wormo-dev", "claude-1", "codex-1", bobKey, daveKey, "space:" + joinedSpaceID}
			if width == 160 {
				order = append(order, carolKey)
			} // the visible managed host; narrow hides children
			chatEqual(t, "start", canvasSelectedNavKey(h), order[0])
			for i := 1; i <= len(order); i++ {
				h.input(chatKey(tea.KeyTab, 0))
				chatEqual(t, "down in drawn order", canvasSelectedNavKey(h), order[i%len(order)])
				chatEqual(t, "Tab doesn't insert an agent tag", h.m.State().Draft, "")
			}
			for i := len(order) - 1; i >= 0; i-- {
				h.input(chatKey(tea.KeyTab, tea.ModShift))
				chatEqual(t, "up in drawn order", canvasSelectedNavKey(h), order[i])
			}
		})
	}
}
