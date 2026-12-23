package chat_test

import (
	"image/color"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/protocol"
)

// canvasJumpTo opens the place Go to numbers n: Ctrl+G, the number, Enter.
// It is the one way by number since /jump and Alt+N went (2026-12-23).
func canvasJumpTo(h *chatHarness, n int) {
	h.input(chatKey('g', tea.ModCtrl))
	v2Type(h, strconv.Itoa(n))
	h.input(chatKey(tea.KeyEnter, 0))
}

func TestNavSpaceManagedAgentJumpSelectsHostBand(t *testing.T) {
	h := canvasNavChat(t, 160, []string{"claude-1", "codex-1"})
	canvasJumpTo(h, canvasJumpNumber(t, canvasGoTo(h), "codex-space"))
	chatEqual(t, "agent address", h.m.State().Draft, "@codex-space ")
	var selected string
	for _, c := range h.m.State().Conversations {
		if c.Selected {
			selected = c.Contact
		}
	}
	chatEqual(t, "selected host", selected, carolKey)
	var row string
	for _, r := range strings.Split(h.m.View().Content, "\n")[1:] { // the sidebar's row, not the top line (§4)
		if strings.Contains(ansi.Strip(r), "carol-mac") {
			row = r
			break
		}
	}
	host := v3StyleAt(t, row, "carol-mac")
	v3ColorEqual(t, "space host primary selected band", host.Bg, color.NRGBA{R: 0x31, G: 0x33, B: 0x37, A: 255}) // sel (§1)
}

func TestNavUnpairedUnnamedHostAgentJumpUsesUniqueMachineScope(t *testing.T) {
	key := "sha256:" + strings.Repeat("5", 64)
	h := spaceChat(t, nil, []protocol.SpaceWorkspace{{Workspace: key, Online: true, Agents: []protocol.SpaceAgent{{Name: "unpaired-builder"}}}}, nil)
	h.input(tea.WindowSizeMsg{Width: 160, Height: 40})
	h.input(chatKey('b', tea.ModCtrl))
	canvasJumpTo(h, canvasJumpNumber(t, canvasGoTo(h), "unpaired-builder"))
	chatEqual(t, "qualified address uses machine key when no name exists", h.m.State().Draft, "@unpaired-builder@5555 ")
	chatEqual(t, "no send", h.m.State().Intent, nil)
}

func TestNavGoToTenOpensTheTenth(t *testing.T) {
	var changed []bool
	agents := []string{"local-01", "local-02", "local-03", "local-04", "local-05", "local-06", "local-07", "local-08", "local-09", "local-10"}
	h := sidebarChatWith(t, 160, &changed, agents)
	chatEqual(t, "fixture number", canvasJumpNumber(t, canvasGoTo(h), "local-09"), 10)
	canvasJumpTo(h, 10)
	chatEqual(t, "Go to 10 opens the tenth", h.m.State().Selected, "local-09")
}
