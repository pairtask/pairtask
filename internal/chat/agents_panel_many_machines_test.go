package chat_test

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The summary stays short however many machines are paired: with 38, the
// agents and what they are doing are still on the screen /agents opens
// with, which is what the panel is for.
func TestAgentsPanelKeepsAgentsOnScreenWithManyMachines(t *testing.T) {
	h := designManyMachines(t)
	v2Command(h, "/agents")
	frame := ansi.Strip(h.m.View().Content)
	if !strings.Contains(frame, "ON THIS MACHINE") {
		t.Errorf("the machines push the agents off the first screen:\n%s", frame)
	}
	v2FrameFits(t, h, 110, 34)
}
