//go:build linux

package server

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestAgentRoomMentionWorksThroughSendTool(t *testing.T) {
	f := roomFixture(t)
	sender := mcpAgent(t, f.agent, "alpha-one")
	recipient, _ := roomPeer(f, "alpha-two", protocol.Version)

	mcpTool(t, sender, "send", map[string]any{
		"to":         protocol.Broadcast,
		"room":       "alpha",
		"message_id": "mcp-room-attention",
		"text":       "Please look at this",
		"mentions":   []string{protocol.OperatorID},
	})

	got := recipient.frame()
	operatorEqual(t, "tool post reached the room normally", got.text("message_id"), "mcp-room-attention")
	requireMentions(t, got, protocol.OperatorID)
	operatorEqual(t, "the tool does not assign a reply", len(got["assignment"]), 0)
}
