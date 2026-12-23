package chat_test

import (
	"testing"
)

func TestNavGoToNumberOpensAnAgentsMachine(t *testing.T) {
	h := canvasNavChat(t, 160, []string{"claude-1", "codex-1"})
	number := canvasJumpNumber(t, canvasGoTo(h), "claude-remote")
	canvasJumpTo(h, number)
	chatEqual(t, "a number in Go to selects the machine", canvasSelectedNavKey(h), bobKey)
	chatEqual(t, "address prefix", h.m.State().Draft, "@claude-remote ")
	chatEqual(t, "jump never sends", h.m.State().Intent, nil)
}

func TestNavOptionProducedCharacterRemainsDraftText(t *testing.T) {
	h := canvasNavChat(t, 160, []string{"claude-1", "codex-1"})
	v2Type(h, "¡")
	chatEqual(t, "printable character is not a nav command", h.m.State().Draft, "¡")
	chatEqual(t, "unchanged selection", canvasSelectedNavKey(h), "All")
}
