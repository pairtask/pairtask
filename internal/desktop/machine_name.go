package desktop

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/pairtask/pairtask/internal/protocol"
)

// NameMachineArgs name one of the operator's machines for a whole space.
type NameMachineArgs struct {
	Space   string `json:"space" jsonschema:"The company space's ID"`
	Machine string `json:"machine" jsonschema:"The machine's full key, as pairbook_members lists it"`
	Name    string `json:"name" jsonschema:"What everyone in the space sees it called; empty shows its own name again"`
}

const nameMachineDescription = "Only at the operator's explicit request, name one of their own machines for everyone in a company space. " +
	"The Pairbook refuses a machine that isn't theirs. Changes how the machine is shown, nothing else."

func addNameMachineTool(s *mcp.Server, n *Node) {
	destructive, openWorld := false, true
	mcp.AddTool(s, &mcp.Tool{Name: "pairbook_name_machine", Description: nameMachineDescription, Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive, OpenWorldHint: &openWorld}},
		func(ctx context.Context, _ *mcp.CallToolRequest, args NameMachineArgs) (*mcp.CallToolResult, struct{}, error) {
			_, err := n.space(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpMapName, Space: args.Space, Node: args.Machine, Name: args.Name})
			return nil, struct{}{}, err
		})
}
