//go:build linux

package main

import (
	"context"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/bridge"
	"github.com/pairtask/pairtask/internal/desktop"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestDesktopClaudeCodeChannelListensAfterMCPInitializationOnlyWhenLaunched(t *testing.T) {
	for _, mode := range []struct {
		name       string
		autoListen bool
		state      string
	}{
		{name: "launcher", autoListen: true, state: "listening_delivery_unconfirmed"},
		{name: "inventory", state: "inactive"},
	} {
		t.Run(mode.name, func(t *testing.T) {
			checkDesktopChannelStartup(t, mode.autoListen, mode.state)
		})
	}
}

func checkDesktopChannelStartup(t *testing.T, autoListen bool, wantState string) {
	t.Helper()
	f := newDesktopMCPFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	server, client := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() {
		done <- runAsAgent(ctx, f.dir, agentFlags{id: "claude-code", channel: true, autoListen: autoListen}, server)
	}()
	defer func() {
		cancel()
		<-done
	}()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "Claude Code"}, nil).Connect(ctx, client, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if session.InitializeResult().Capabilities.Experimental["claude/channel"] == nil {
		t.Fatal("the channel was not advertised")
	}
	awaitTrue(t, "channel reaches "+wantState+" after MCP initialization", func() bool {
		var status bridge.ListenerStatus
		decodeDesktopMCP(t, desktopTool(t, session, "listener_status", map[string]any{}), &status)
		return status.State == wantState && status.AgentChannelStatus == expectedChannel(autoListen)
	})
	if !autoListen {
		desktopTool(t, session, "listen", map[string]any{})
	}
	expectDesktopChannel(t, f, true, expectedChannel(true))
	expectLocalAgent(t, session, testLocalAgent{
		AgentID: "claude-code", Online: true, WakeState: "listening", AgentChannelStatus: expectedChannel(true),
	})
	session.Close()
	expectDesktopChannel(t, f, false, protocol.AgentChannelStatus{})

	if !autoListen {
		advertised, err := bridge.Dial(ctx, bridge.ClientConfig{SocketPath: desktop.AgentSocketPath(f.dir), AgentID: "claude-code", ChannelAdvertised: true})
		if err != nil {
			t.Fatal(err)
		}
		defer advertised.Close()
		expectDesktopChannel(t, f, true, expectedChannel(false))
	}
}

func expectedChannel(active bool) protocol.AgentChannelStatus {
	out := protocol.AgentChannelStatus{ChannelAdvertised: true, ChannelActive: active}
	if active {
		out.HostDelivery = "unconfirmed"
	}
	return out
}

func expectDesktopChannel(t *testing.T, f *desktopMCPFixture, online bool, want protocol.AgentChannelStatus) {
	t.Helper()
	awaitTrue(t, "owner can observe the current channel state", func() bool {
		var out desktop.AgentsStatusResult
		decodeDesktopMCP(t, desktopTool(t, f.client, "agents_status", map[string]any{}), &out)
		return slices.ContainsFunc(out.Agents, func(a protocol.AgentRead) bool {
			return a.AgentID == "claude-code" && a.Online == online && a.AgentChannelStatus == want
		})
	})
}
