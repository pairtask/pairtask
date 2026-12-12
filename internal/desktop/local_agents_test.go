package desktop

import (
	"reflect"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestLocalAgentListPrefersTheLiveSessionInEitherOrder(t *testing.T) {
	listening := protocol.AgentChannelStatus{
		ChannelAdvertised: true,
		ChannelActive:     true,
		HostDelivery:      "unconfirmed",
	}
	snapshot := protocol.StatusSnapshot{
		SessionsTruncated: true,
		Sessions: []protocol.SessionStatus{
			{AgentID: "claude-code", State: "disconnected"},
			{State: "transport_connected"},
			{AgentID: "claude-code", State: "transport_connected", AgentChannelStatus: listening},
			{AgentID: "claude-code", State: "stale"},
			{AgentID: "claude-desktop", State: "disconnected"},
		},
	}
	want := localAgentsResult{
		Agents: []localAgent{
			{AgentID: "claude-code", Online: true, WakeState: "listening", AgentChannelStatus: listening},
			{AgentID: "claude-desktop", WakeState: "not_running"},
		},
		Truncated: true,
	}
	if got := localAgentList(snapshot); !reflect.DeepEqual(got, want) {
		t.Fatalf("local agents = %#v, want %#v", got, want)
	}
}
