package desktop

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/pairtask/pairtask/internal/protocol"
)

// ReviewGrantsArgs names the contact whose review permissions the owner
// wants to see. Listing does not mark any messages read or alter grants.
type ReviewGrantsArgs struct {
	Contact string `json:"contact" jsonschema:"The paired workspace's full identity key"`
}

// SetReviewGrantArgs changes the selected agent's grant using the same
// broker operation as /pair reviews. Publishing and formal review are
// explicit options, not implied by either active mode.
type SetReviewGrantArgs struct {
	Contact string `json:"contact" jsonschema:"The paired workspace's full identity key"`
	Agent   string `json:"agent" jsonschema:"The named local agent ID whose permission to change"`
	Mode    string `json:"mode" jsonschema:"ask, auto, or off"`
	Publish bool   `json:"publish" jsonschema:"Allow publishing the review"`
	Formal  bool   `json:"formal" jsonschema:"Allow formal review; requires publish"`
}

// ReviewGrantsResult contains the active grants in the broker's current
// contact page. No grant means neither an active ask nor auto permission;
// it does not distinguish an explicit denial from no decision.
type ReviewGrantsResult struct {
	Contact string                     `json:"contact"`
	Grants  []protocol.ReviewGrantView `json:"grants"`
}

func (n *Node) reviewGrants(ctx context.Context, args ReviewGrantsArgs) (ReviewGrantsResult, error) {
	return n.reviewGrantPage(ctx, protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpList, ContactKey: args.Contact})
}

func (n *Node) setReviewGrant(ctx context.Context, args SetReviewGrantArgs) (ReviewGrantsResult, error) {
	if err := protocol.ValidateAgentID(args.Agent); err != nil {
		return ReviewGrantsResult{}, err
	}
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpReviewGrant,
		ContactKey: args.Contact, MessageID: uuid.NewString(), ContactAgents: []string{args.Agent},
		ContactReviewGrant: &protocol.ContactReviewGrant{Mode: args.Mode, Publish: args.Publish, Formal: args.Formal}}
	if err := protocol.ValidateContactRequest(msg); err != nil {
		return ReviewGrantsResult{}, err
	}
	return n.reviewGrantPage(ctx, msg)
}

func (n *Node) reviewGrantPage(ctx context.Context, msg protocol.Message) (ReviewGrantsResult, error) {
	out, err := n.ask(ctx, msg, protocol.TypeOperatorContactResult)
	if err != nil || out.ContactPage == nil {
		return ReviewGrantsResult{}, errors.Join(err, missing(out.ContactPage == nil))
	}
	return ReviewGrantsResult{Contact: out.ContactPage.Contact, Grants: append([]protocol.ReviewGrantView{}, out.ContactPage.ReviewGrants...)}, nil
}

func addReviewGrantTools(s *mcp.Server, n *Node) {
	mcp.AddTool(s, &mcp.Tool{Name: "review_grants", Description: "Read the active review grants for one paired workspace, without marking any messages read. No grant means neither active ask nor auto permission.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ *mcp.CallToolRequest, args ReviewGrantsArgs) (*mcp.CallToolResult, ReviewGrantsResult, error) {
			out, err := n.reviewGrants(ctx, args)
			return nil, out, err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "set_review_grant", Description: "Only at the Mac owner's explicit request, set what the paired workspace may ask of one named local agent: ask (approval required), auto, or off (withhold requests not yet dispatched). Publishing and formal review are explicit options. This changes no messaging share; returns the active review grants."},
		func(ctx context.Context, _ *mcp.CallToolRequest, args SetReviewGrantArgs) (*mcp.CallToolResult, ReviewGrantsResult, error) {
			out, err := n.setReviewGrant(ctx, args)
			return nil, out, err
		})
}
