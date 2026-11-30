package desktop

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/protocol"
)

type UnpairArgs struct {
	Contact   string `json:"contact"`
	Confirm   string `json:"confirm"`
	Epoch     int64  `json:"epoch"`
	Operation string `json:"operation"`
}

type AllowArgs struct {
	Contact   string `json:"contact"`
	Operation string `json:"operation"`
}

// endPairing asks the broker to unpair or block the exact pairing.
func (n *Node) endPairing(ctx context.Context, op string, args UnpairArgs) (*mcp.CallToolResult, *protocol.ContactUnpairView, error) {
	if args.Operation == "" {
		return nil, nil, errors.New("an operation ID is required")
	}
	if err := n.splitServed(ctx); err != nil {
		return nil, nil, err
	}
	out, err := n.ask(ctx, protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: op, ContactKey: args.Contact, ContactConfirm: args.Confirm, ContactEpoch: args.Epoch, MessageID: args.Operation}, protocol.TypeOperatorContactResult)
	if err != nil {
		return nil, nil, err
	}
	return nil, out.ContactUnpaired, missing(out.ContactUnpaired == nil)
}

// errUnsplit refuses unpair, block and allow on an agent from before they
// were split (#507): its unpair also blocks the machine in every team
// space, which pair_unpair no longer says, so nothing is sent to it.
var errUnsplit = errors.New("the running Pairtask agent is older than this app: its unpair also blocks the machine in every team space. Update or restart the agent, then try again; nothing was changed")

// splitServed: the agent answering splits unpair from block.
func (n *Node) splitServed(ctx context.Context) error {
	snap, err := n.pairing(ctx)
	if err != nil {
		return err
	}
	if !snap.BlockAvailable {
		return errUnsplit
	}
	return nil
}

type LeaveArgs struct {
	Space   string `json:"space"`
	Confirm string `json:"confirm"`
}

func addDisconnectTools(s *mcp.Server, n *Node) {
	yes := true
	destructive := &mcp.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &yes}
	mcp.AddTool(s, &mcp.Tool{Name: "pair_unpair", Description: "End the exact direct pairing confirmed by the operator. Keep its conversation history. A team space both machines are in may connect it again; pair_block refuses it there too. Use the displayed full key and pairing epoch; reuse the operation ID for a retry.", Annotations: destructive},
		func(ctx context.Context, _ *mcp.CallToolRequest, args UnpairArgs) (*mcp.CallToolResult, *protocol.ContactUnpairView, error) {
			return n.endPairing(ctx, protocol.ContactOpUnpair, args)
		})
	mcp.AddTool(s, &mcp.Tool{Name: "pair_block", Description: "Block the exact machine confirmed by the operator: end its pairing as pair_unpair does, and refuse it in every team space until pair_allow. Keep its conversation history. Use the displayed full key and pairing epoch; reuse the operation ID for a retry.", Annotations: destructive},
		func(ctx context.Context, _ *mcp.CallToolRequest, args UnpairArgs) (*mcp.CallToolResult, *protocol.ContactUnpairView, error) {
			return n.endPairing(ctx, protocol.ContactOpBlock, args)
		})
	mcp.AddTool(s, &mcp.Tool{Name: "pair_allow", Description: "Lift the operator's block of a machine, by its full key from pair_status blocked. Pairs nothing: a team space both machines are in may connect it again. Reuse the operation ID for a retry.", Annotations: &mcp.ToolAnnotations{OpenWorldHint: &yes}},
		func(ctx context.Context, _ *mcp.CallToolRequest, args AllowArgs) (*mcp.CallToolResult, *protocol.ContactAllowView, error) {
			if args.Operation == "" {
				return nil, nil, errors.New("an operation ID is required")
			}
			if err := n.splitServed(ctx); err != nil {
				return nil, nil, err
			}
			out, err := n.ask(ctx, protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpAllow, ContactKey: args.Contact, MessageID: args.Operation}, protocol.TypeOperatorContactResult)
			if err != nil {
				return nil, nil, err
			}
			return nil, out.ContactAllowed, missing(out.ContactAllowed == nil)
		})
	mcp.AddTool(s, &mcp.Tool{Name: "pairbook_leave", Description: "Leave the exact Pairbook space confirmed by the operator. Revokes this workspace's membership before removing its saved space.", Annotations: destructive},
		func(ctx context.Context, _ *mcp.CallToolRequest, args LeaveArgs) (*mcp.CallToolResult, struct{}, error) {
			return nil, struct{}{}, n.leaveSpace(ctx, args)
		})
}
