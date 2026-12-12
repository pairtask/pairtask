//go:build linux

package main

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/bridge"
	"github.com/pairtask/pairtask/internal/desktop"
	"github.com/pairtask/pairtask/internal/protocol"
)

type testLocalAgent struct {
	protocol.AgentChannelStatus
	AgentID   string `json:"agent_id"`
	Online    bool   `json:"online"`
	WakeState string `json:"wake_state"`
}

func TestDesktopLocalAgentsWorksFromPassiveCopyOfConnectedAgent(t *testing.T) {
	f := newDesktopMCPFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	socket := desktop.AgentSocketPath(f.dir)
	owner, err := bridge.Dial(ctx, bridge.ClientConfig{SocketPath: socket, AgentID: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	offline, err := bridge.Dial(ctx, bridge.ClientConfig{SocketPath: socket, AgentID: "claude-desktop"})
	if err != nil {
		t.Fatal(err)
	}
	offline.Close()

	server, client := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- runAsAgent(ctx, f.dir, agentFlags{id: "codex"}, server) }()
	defer func() {
		cancel()
		<-done
	}()
	passive, err := mcp.NewClient(&mcp.Implementation{Name: "Codex"}, nil).Connect(ctx, client, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer passive.Close()

	expectLocalAgent(t, passive, testLocalAgent{AgentID: "codex", Online: true, WakeState: "manual_only"})
	expectLocalAgent(t, passive, testLocalAgent{AgentID: "claude-desktop", WakeState: "not_running"})
	if err := owner.Send(ctx, "codex", "the original owner still has the inbox"); err != nil {
		t.Fatal(err)
	}
	inbox, err := owner.Receive(ctx, 10, 5*time.Second)
	if err != nil || len(inbox.Messages) != 1 {
		t.Fatalf("the original owner could not read its own message: %v, %#v", err, inbox)
	}
}

func expectLocalAgent(t *testing.T, session *mcp.ClientSession, want testLocalAgent) {
	t.Helper()
	awaitTrue(t, "local_agents reports "+want.AgentID+" as "+want.WakeState, func() bool {
		var got struct {
			Agents []testLocalAgent `json:"agents"`
		}
		decodeDesktopMCP(t, desktopTool(t, session, "local_agents", map[string]any{}), &got)
		i := slices.IndexFunc(got.Agents, func(a testLocalAgent) bool { return a.AgentID == want.AgentID })
		return i >= 0 && got.Agents[i] == want
	})
}
