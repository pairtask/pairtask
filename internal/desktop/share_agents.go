package desktop

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/pairtask/pairtask/internal/protocol"
)

// share_agents (#503): an agent with its own inbox on this Mac talks with a
// paired workspace only once the Mac's owner shares it there, as /pair
// share does on a Box. One share works both ways: the agent may write to
// that workspace, and the workspace may write to it.

// ShareAgentsArgs is share_agents' argument.
type ShareAgentsArgs struct {
	Contact string   `json:"contact" jsonschema:"The paired workspace, by its identity key"`
	Agents  []string `json:"agents" jsonschema:"This Mac's agent IDs, each an app connected with its own inbox (e.g. claude-desktop, codex)"`
	Share   bool     `json:"share" jsonschema:"true lets them talk with that workspace; false stops it"`
}

// ShareAgentsResult is what the workspace may now reach here.
type ShareAgentsResult struct {
	Contact string   `json:"contact"`
	Shared  []string `json:"shared"`
}

const shareAgentsDescription = "Let agents on this Mac that have their own inbox talk with one paired workspace, both ways, or stop. " +
	"Only the Mac's owner can do this; the answer lists every agent shared with that workspace now."

var errNoAgents = errors.New("name at least one of this Mac's agents")

func (n *Node) shareAgents(ctx context.Context, args ShareAgentsArgs) (ShareAgentsResult, error) {
	if len(args.Agents) == 0 {
		return ShareAgentsResult{}, errNoAgents
	}
	op := protocol.ContactOpUnshare
	if args.Share {
		op = protocol.ContactOpShare
	}
	out, err := n.ask(ctx, protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: op, MessageID: uuid.NewString(),
		ContactKey: strings.TrimSpace(args.Contact), ContactAgents: args.Agents}, protocol.TypeOperatorContactResult)
	if err != nil || out.ContactPage == nil {
		return ShareAgentsResult{}, errors.Join(err, missing(out.ContactPage == nil))
	}
	return ShareAgentsResult{Contact: out.ContactPage.Contact, Shared: append([]string{}, out.ContactPage.Shared...)}, nil
}

func addShareTools(s *mcp.Server, n *Node) {
	additive := false
	mcp.AddTool(s, &mcp.Tool{Name: "share_agents", Description: shareAgentsDescription, Annotations: &mcp.ToolAnnotations{DestructiveHint: &additive}},
		func(ctx context.Context, _ *mcp.CallToolRequest, args ShareAgentsArgs) (*mcp.CallToolResult, ShareAgentsResult, error) {
			out, err := n.shareAgents(ctx, args)
			return nil, out, err
		})
}
