package desktop

import (
	"context"
	"errors"
	"slices"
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
	args.Contact = strings.TrimSpace(args.Contact)
	if err := n.checkShareable(ctx, args); err != nil {
		return ShareAgentsResult{}, err
	}
	op := protocol.ContactOpUnshare
	if args.Share {
		op = protocol.ContactOpShare
	}
	out, err := n.ask(ctx, protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: op, MessageID: uuid.NewString(),
		ContactKey: args.Contact, ContactAgents: args.Agents}, protocol.TypeOperatorContactResult)
	if err != nil || out.ContactPage == nil {
		return ShareAgentsResult{}, errors.Join(err, missing(out.ContactPage == nil))
	}
	return ShareAgentsResult{Contact: out.ContactPage.Contact, Shared: append([]string{}, out.ContactPage.Shared...)}, nil
}

func addShareTools(s *mcp.Server, n *Node) {
	// No DestructiveHint: an unshare withholds messages waiting for the agent.
	mcp.AddTool(s, &mcp.Tool{Name: "share_agents", Description: shareAgentsDescription},
		func(ctx context.Context, _ *mcp.CallToolRequest, args ShareAgentsArgs) (*mcp.CallToolResult, ShareAgentsResult, error) {
			out, err := n.shareAgents(ctx, args)
			return nil, out, err
		})
}

// checkShareable refuses, before anything changes, a share of anything but
// this Mac's own agents by name: never "*", never a name the Mac doesn't
// know. An unshare may also name what is shared with that workspace now,
// so a grant to an agent that has since gone stays removable.
func (n *Node) checkShareable(ctx context.Context, args ShareAgentsArgs) error {
	if len(args.Agents) == 0 {
		return errNoAgents
	}
	if slices.Contains(args.Agents, "*") {
		return errors.New(`name each agent; "*" isn't accepted here`)
	}
	known, err := n.shareableAgents(ctx, args)
	if err != nil {
		return err
	}
	for _, a := range args.Agents {
		if !slices.Contains(known, a) {
			return errors.New(quoted(a) + " isn't an agent on this Mac; its agents: " + strings.Join(known, ", "))
		}
	}
	return nil
}

// shareableAgents are the agents this Mac knows, online or not, and for an
// unshare also those shared with the workspace now.
func (n *Node) shareableAgents(ctx context.Context, args ShareAgentsArgs) ([]string, error) {
	status, err := n.agentsStatus(ctx)
	if err != nil {
		return nil, err
	}
	known := make([]string, 0, len(status.Agents))
	for _, a := range status.Agents {
		known = append(known, a.AgentID)
	}
	if args.Share {
		return known, nil
	}
	out, err := n.ask(ctx, protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpList, ContactKey: args.Contact},
		protocol.TypeOperatorContactResult)
	if err != nil || out.ContactPage == nil {
		return nil, errors.Join(err, missing(out.ContactPage == nil))
	}
	return append(known, out.ContactPage.Shared...), nil
}
