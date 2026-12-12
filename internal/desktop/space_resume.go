package desktop

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Resuming a link its spaces hold paused (#608): it resumes by itself once
// its space's Pairbook answers; pair_resume is the operator's button to try
// now, and says how each space's read went.

// PairResumeArgs name the paused link.
type PairResumeArgs struct {
	Contact string `json:"contact" jsonschema:"The paused machine's full key, as pair_status lists it"`
}

// PairResumeResult is each space's map read again: ok, or why not.
type PairResumeResult struct {
	Retried []protocol.SpaceRetry `json:"retried"`
}

const pairResumeDescription = "At the operator's request, try now to resume a link pair_status shows paused with paused_reason pairbook_unreachable: " +
	"reads again the maps of the spaces that made it. It resumes by itself once they answer; this only tries sooner. " +
	"Says per space whether the read worked, and why not. Never unpairs or pairs anything."

func addPairResumeTool(s *mcp.Server, n *Node) {
	additive, openWorld := false, true
	mcp.AddTool(s, &mcp.Tool{Name: "pair_resume", Description: pairResumeDescription, Annotations: &mcp.ToolAnnotations{DestructiveHint: &additive, OpenWorldHint: &openWorld}},
		func(ctx context.Context, _ *mcp.CallToolRequest, args PairResumeArgs) (*mcp.CallToolResult, PairResumeResult, error) {
			out, err := n.space(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpMapRetry, Contact: args.Contact})
			if err != nil {
				return nil, PairResumeResult{}, err
			}
			return nil, PairResumeResult{Retried: out.Retried}, nil
		})
}
