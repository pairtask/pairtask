package main

import (
	"context"
	"flag"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/pairtask/pairtask/internal/bridge"
	"github.com/pairtask/pairtask/internal/desktop"
)

// agentFlags are mcp's flags for running as one of this Mac's agents.
type agentFlags struct {
	id                  string
	channel, autoListen bool
}

func (a *agentFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&a.id, "agent-id", "", "run as this Mac's agent ID (e.g. claude-desktop, codex): its own inbox, rooms, mentions and replies, as a Box agent; empty runs as the Mac's owner")
	fs.BoolVar(&a.channel, "claude-channel", false, "advertise Claude Code's channel capability for an opted-in host and active listener")
	fs.BoolVar(&a.autoListen, "auto-listen", false, "activate the Claude channel after initialization in a session launched explicitly for Pairtask")
}

// announceBudget bounds the announcement an app's own agent makes as it
// starts.
const announceBudget = 30 * time.Second

// announceAtStart makes the app's own agent known as the app starts, so a
// restart is all it takes for this Mac to list it, ready to share and to
// grant reviews to (Siamion, 2026-12-10: restarting wasn't enough; it had
// to be prompted). It doesn't hold the agent's inbox: an app may start this
// more than once, or only to list its tools. A failure is quiet: the first
// tool call registers, and reports it.
func announceAtStart(ctx context.Context, c *bridge.LazyClient) {
	ctx, cancel := context.WithTimeout(ctx, announceBudget)
	defer cancel()
	_ = c.Announce(ctx)
}

// runAsAgent serves agent's MCP tools on transport: the same tools a Box
// agent has, registered with this Mac's node at its agent socket. The node
// itself is kept running by this process's copy (it owns it, or forwards
// to the copy that does), and the client reconnects when another copy
// takes the node over, after one call reports the gap.
func runAsAgent(ctx context.Context, dir string, agent agentFlags, transport mcp.Transport) error {
	socket := desktop.AgentSocketPath(dir)
	c, err := bridge.NewRedialingClient(bridge.ClientConfig{SocketPath: socket, AgentID: agent.id,
		Harness: "pairtask-desktop", ChannelAdvertised: agent.channel})
	if err != nil {
		return err
	}
	defer c.Close()
	if !agent.autoListen {
		announcing, stop := context.WithCancel(ctx)
		defer stop() // before c.Close, which waits for an announcement under way
		go announceAtStart(announcing, c)
	}
	run := func(s *mcp.Server, t mcp.Transport) error {
		desktop.AddLocalAgentsTool(s, socket)
		return s.Run(ctx, t)
	}
	if !agent.channel {
		return run(bridge.NewMCP(c), transport)
	}
	t := &bridge.ChannelTransport{Transport: transport}
	listener := bridge.NewListener(ctx, c, t)
	defer listener.Close()
	if agent.autoListen {
		return run(bridge.NewAutoChannelMCP(listener), t)
	}
	return run(bridge.NewHostMCP(listener, true), t)
}
