package chat_test

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// The sidebar and Go to are the legend of the name colours: agents with no
// message in the open conversation take the next free colour too, so no
// two rows share one while a colour is free. claude-1 and codex-wormo-1
// prefer the same slot; before, both rows were olive.
func TestChatLegendRepeatsNoColourWhileOneIsFree(t *testing.T) {
	var changed []bool
	agents := []string{"claude-1", "codex-1", "claude-wormo-1", "codex-wormo-1"}
	h := sidebarChatWith(t, 160, &changed, agents)
	requireOwnColours(t, h, "sidebar", agents)
	h.input(chatKey('g', tea.ModCtrl))
	requireOwnColours(t, h, "Go to", agents)
}

// requireOwnColours fails when two of the agents' rows have one colour, or
// a row has none.
func requireOwnColours(t *testing.T, h *chatHarness, where string, agents []string) {
	t.Helper()
	seen := map[string]string{}
	for _, agent := range agents {
		colour := fmt.Sprint(v3StyleAt(t, legendRow(t, h, agent), agent).Fg)
		chatEqual(t, where+": "+agent+" has a colour", colour != "<nil>", true)
		if other, taken := seen[colour]; taken {
			t.Fatalf("%s: %s and %s share %s", where, other, agent, colour)
		}
		seen[colour] = agent
	}
}

// legendRow is the nav's row that names the agent: the first row of the
// frame whose text is the name at a word's end.
func legendRow(t *testing.T, h *chatHarness, agent string) string {
	t.Helper()
	for _, row := range strings.Split(h.m.View().Content, "\n") {
		if strings.Contains(ansi.Strip(row)+" ", " "+agent+" ") {
			return row
		}
	}
	t.Fatalf("no row names %s", agent)
	return ""
}
