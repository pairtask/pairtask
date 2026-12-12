//go:build linux

package main

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/bridge"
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
		return status.State == wantState
	})
}
