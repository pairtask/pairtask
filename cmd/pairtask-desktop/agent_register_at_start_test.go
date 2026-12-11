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

// An app with its own inbox shows on this Mac as soon as it starts, before
// any tool call: restarting the app is enough to list it, ready to share
// and to grant reviews to (Siamion, 2026-12-10: it had to be prompted).
func TestAppAgentRegistersWhenItStarts(t *testing.T) {
	f := newDesktopMCPFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server, _ := mcp.NewInMemoryTransports() // no client ever calls a tool
	done := make(chan error, 1)
	go func() { done <- runAsAgent(ctx, f.dir, agentFlags{id: "claude-desktop"}, server) }()
	awaitTrue(t, "claude-desktop registered without a tool call", func() bool {
		var out desktop.AgentsStatusResult
		decodeDesktopMCP(t, desktopTool(t, f.client, "agents_status", map[string]any{}), &out)
		return slices.ContainsFunc(out.Agents, func(a protocol.AgentRead) bool { return a.AgentID == "claude-desktop" })
	})
	// The idle app doesn't hold the inbox: another copy of it can work.
	awaitTrue(t, "another copy of the app connected", func() bool {
		other, err := bridge.Dial(ctx, bridge.ClientConfig{SocketPath: desktop.AgentSocketPath(f.dir), AgentID: "claude-desktop", Harness: "test"})
		if err != nil {
			return false
		}
		other.Close()
		return true
	})
	cancel()
	<-done
}

// awaitTrue polls until ok holds, and fails naming what never did.
func awaitTrue(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); !ok(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
	}
}
