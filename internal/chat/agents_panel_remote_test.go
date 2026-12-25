package chat

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

// An agent on a paired machine that posted in a room here isn't on this
// machine, so the panel never calls it offline here: Siamion's screenshots
// of 2026-12-25 listed two agents who had just answered him as idle on
// this machine.
func TestAgentsPanelLeavesOutAnotherMachinesAgents(t *testing.T) {
	m := reviewAgentsModel(120)
	m.baseline, m.conn = true, Connected
	m.agents.list = []protocol.AgentPresence{{AgentID: "claude-1"}}
	m.timeline.insert(newEntry(protocol.Message{Type: protocol.TypeMsg, MessageID: "r1", Seq: 1, From: "claude-code", To: "*",
		Origin: protocol.OriginRemote, Remote: &protocol.Remote{Contact: "sha256:" + strings.Repeat("1", 64), Label: "home-mac", Sender: "claude-code"}}, "received", false))

	panel := ansi.Strip(strings.Join(m.agentsPanelRows(), "\n"))
	if strings.Contains(panel, "1 offline here") {
		t.Errorf("an agent on another machine is counted as offline here:\n%s", panel)
	}
	_, here, _ := strings.Cut(panel, "ON THIS MACHINE")
	if strings.Contains(here, "claude-code") {
		t.Errorf("an agent on another machine is listed on this one:\n%s", panel)
	}
}
