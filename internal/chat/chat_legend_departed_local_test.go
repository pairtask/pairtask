package chat_test

import (
	"image/color"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestChatLegendUsesFreeColoursAfterDepartedSenders(t *testing.T) {
	fixture := roomSenderFixture{
		senders: []string{"away-a", "away-b", "away-c", "away-d", "away-e"},
		roster:  []string{"claude-1", "claude-wormo-1", "codex-1", "codex-wormo-1"},
	}
	h := fixture.open(t, color.Black)
	roomChatOpen(h, "alpha")
	requireOwnColours(t, h, "sidebar", fixture.roster)
	h.input(chatKey('g', tea.ModCtrl))
	requireOwnColours(t, h, "Go to", fixture.roster)
}
