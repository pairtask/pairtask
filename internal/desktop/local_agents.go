package desktop

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/status"
)

type localAgent struct {
	protocol.AgentChannelStatus
	AgentID   string `json:"agent_id"`
	Online    bool   `json:"online"`
	WakeState string `json:"wake_state"`
}

type localAgentsResult struct {
	Agents    []localAgent `json:"agents"`
	Truncated bool         `json:"truncated"`
}

// AddLocalAgentsTool gives a Desktop agent the local IDs it can put in send.
// The status request needs no agent registration.
func AddLocalAgentsTool(s *mcp.Server, socket string) {
	openWorld := false
	mcp.AddTool(s, &mcp.Tool{
		Name:        "local_agents",
		Description: "List agent IDs known to this Pairtask Desktop node, their broker connection and wake state. Listening means that the agent adapter is active with host delivery unconfirmed. Recent disconnected agents may appear as not_running, and truncated means some agents may be missing.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &openWorld},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, localAgentsResult, error) {
		snapshot, err := status.Fetch(ctx, socket)
		if err != nil {
			return nil, localAgentsResult{}, err
		}
		return nil, localAgentList(snapshot), nil
	})
}

func localAgentList(snapshot protocol.StatusSnapshot) localAgentsResult {
	out := localAgentsResult{Agents: []localAgent{}, Truncated: snapshot.SessionsTruncated}
	positions := make(map[string]int, len(snapshot.Sessions))
	for _, s := range snapshot.Sessions {
		if s.AgentID == "" {
			continue
		}
		agent := localAgentFromSession(s)
		i, seen := positions[s.AgentID]
		switch {
		case !seen:
			positions[s.AgentID] = len(out.Agents)
			out.Agents = append(out.Agents, agent)
		case agent.Online:
			// A live session takes precedence over history in either order.
			out.Agents[i] = agent
		}
	}
	return out
}

func localAgentFromSession(s protocol.SessionStatus) localAgent {
	out := localAgent{AgentID: s.AgentID, WakeState: "not_running"}
	if s.State == "transport_connected" {
		out.Online = true
		out.AgentChannelStatus = s.AgentChannelStatus
		out.WakeState = "manual_only"
		if s.ChannelActive {
			out.WakeState = "listening"
		}
	}
	return out
}
