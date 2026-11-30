//go:build linux

package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/pairtask/pairtask/internal/bridge"
	"github.com/pairtask/pairtask/internal/desktop"
	"github.com/pairtask/pairtask/internal/protocol"
)

// #503: an app on a Mac with its own inbox talks with a paired workspace
// once the Mac's owner shares it there, both ways, and not before or after.
func TestAMacsOwnInboxAgentTalksWithAPeerOnlyWhileShared(t *testing.T) {
	f := newDesktopMCPFixture(t)
	f.redeem(t)
	worker := f.b.connectAgent(t, "b-worker")
	f.b.shareAgents(t, f.identity, "b-worker")
	claude := connectMacAgent(t, f.dir, "claude-desktop")
	heard := &heardTexts{agent: worker, texts: map[string]bool{}}

	// A send is written first and refused after: wait for its own refusal
	// before sharing, so the share can't overtake it.
	mustSend(t, claude, bridge.SendRequest{Workspace: f.bIdentity, To: "b-worker", Text: "before sharing", MessageID: "pre-share"})
	awaitRefusal(t, claude, "pre-share")
	f.setShared(t, true, []string{"claude-desktop"})
	mustSend(t, claude, bridge.SendRequest{Workspace: f.bIdentity, To: "b-worker", Text: "hello from claude-desktop"})
	awaitDesktop(t, "the shared agent's message reaches the peer", func() bool { return heard.has(t, "hello from claude-desktop") })
	if heard.has(t, "before sharing") {
		t.Fatal("a message sent before sharing reached the peer")
	}
	mustSend(t, worker, bridge.SendRequest{Workspace: f.identity, To: "claude-desktop", Text: "hello back"})
	awaitAgentMessage(t, claude, "hello back")
	if inbox := f.inbox(t); len(inbox.Conversations) != 1 || !slices.Equal(inbox.Conversations[0].Shared, []string{"claude-desktop"}) {
		t.Fatalf("the inbox doesn't say what is shared: %+v", inbox.Conversations)
	}

	f.setShared(t, false, nil)
	mustSend(t, claude, bridge.SendRequest{Workspace: f.bIdentity, To: "b-worker", Text: "after unsharing", MessageID: "post-unshare"})
	awaitRefusal(t, claude, "post-unshare")
	if heard.has(t, "after unsharing") {
		t.Fatal("a message sent after unsharing reached the peer")
	}
}

// heardTexts is every text an agent has received, kept across reads.
type heardTexts struct {
	agent *bridge.Client
	texts map[string]bool
}

func (h *heardTexts) has(t *testing.T, text string) bool {
	t.Helper()
	inbox, err := h.agent.Receive(context.Background(), 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range inbox.Messages {
		var p struct {
			Text string `json:"text"`
		}
		if m.Type == protocol.TypeMsg && json.Unmarshal(m.Payload, &p) == nil {
			h.texts[p.Text] = true
		}
	}
	return h.texts[text]
}

func mustSend(t *testing.T, agent *bridge.Client, req bridge.SendRequest) {
	t.Helper()
	if err := tryAgentSend(agent, req); err != nil {
		t.Fatalf("send %q: %v", req.Text, err)
	}
}

func TestShareAgentsRefusesWildcardsAndStrangersBeforeAnyChange(t *testing.T) {
	f := newDesktopMCPFixture(t)
	f.redeem(t)
	connectMacAgent(t, f.dir, "codex").Close() // registered, then offline: still this Mac's agent
	for name, agents := range map[string][]string{"none": {}, "wildcard": {"*"}, "stranger": {"never-here"}, "mixed": {"codex", "never-here"}} {
		if f.shareRefused(t, true, agents) == "" {
			t.Fatalf("%s: sharing %v succeeded", name, agents)
		}
	}
	if shared := f.inbox(t).Conversations[0].Shared; len(shared) != 0 {
		t.Fatalf("a refused share changed what is shared: %v", shared)
	}
	f.shareOK(t, true, []string{"codex"}, []string{"codex"}) // an offline agent of this Mac can be shared
}

func TestAStaleGrantStaysRemovable(t *testing.T) {
	f := newDesktopMCPFixture(t)
	f.redeem(t)
	// A grant to a name this Mac no longer knows, made the way a Box does.
	resp := f.a.Call(context.Background(), protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpShare,
		MessageID: "stale-grant", ContactKey: f.bIdentity, ContactAgents: []string{"gone-app"}})
	if resp.ContactPage == nil || !slices.Equal(resp.ContactPage.Shared, []string{"gone-app"}) {
		t.Fatalf("setup share: %+v", resp)
	}
	if f.shareRefused(t, true, []string{"gone-app"}) == "" {
		t.Fatal("a new share of an unknown name succeeded")
	}
	f.shareOK(t, false, []string{"gone-app"}, nil)
}

// shareOK shares or unshares agents with B and checks what is shared now.
func (f *desktopMCPFixture) shareOK(t *testing.T, share bool, agents, want []string) {
	t.Helper()
	var out desktop.ShareAgentsResult
	decodeDesktopMCP(t, desktopTool(t, f.client, "share_agents", map[string]any{"contact": f.bIdentity, "agents": agents, "share": share}), &out)
	if !slices.Equal(out.Shared, want) {
		t.Fatalf("share_agents(%v, %v) left %v, want %v", share, agents, out.Shared, want)
	}
}

// shareRefused is the refusal of a share_agents call, or "" if it worked.
func (f *desktopMCPFixture) shareRefused(t *testing.T, share bool, agents []string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := f.client.CallTool(ctx, &mcp.CallToolParams{Name: "share_agents", Arguments: map[string]any{"contact": f.bIdentity, "agents": agents, "share": share}})
	if err != nil {
		return err.Error()
	}
	if !result.IsError {
		return ""
	}
	return "refused"
}

// setShared shares agents with B, or unshares claude-desktop, and checks
// what the answer says is shared now.
func (f *desktopMCPFixture) setShared(t *testing.T, share bool, want []string) {
	t.Helper()
	var out desktop.ShareAgentsResult
	decodeDesktopMCP(t, desktopTool(t, f.client, "share_agents", map[string]any{"contact": f.bIdentity, "agents": []string{"claude-desktop"}, "share": share}), &out)
	if out.Contact != f.bIdentity || !slices.Equal(out.Shared, want) {
		t.Fatalf("share_agents(%v) answered %+v, want %v", share, out, want)
	}
}

// connectMacAgent is an app connected to the Mac's node with its own inbox,
// as pairtask-desktop mcp --agent-id does.
func connectMacAgent(t *testing.T, dir, id string) *bridge.Client {
	t.Helper()
	agent, err := bridge.Dial(context.Background(), bridge.ClientConfig{SocketPath: desktop.AgentSocketPath(dir), AgentID: id, Harness: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(agent.Close)
	return agent
}

func tryAgentSend(agent *bridge.Client, req bridge.SendRequest) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := agent.SendMessage(ctx, req)
	return err
}

// awaitRefusal waits for the broker's refusal of the agent's message id: a
// message from an agent not shared with that workspace.
func awaitRefusal(t *testing.T, agent *bridge.Client, id string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := agent.WaitReply(ctx, id, "b-worker", 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if out.Outcome != "broker_error" {
		t.Fatalf("message %s: outcome %s %+v, want its refusal", id, out.Outcome, out.Inbox.Messages)
	}
	if detail := out.Inbox.Messages[0].Detail; !strings.Contains(detail, "not shared") {
		t.Fatalf("message %s refused for %q, want not shared", id, detail)
	}
}
