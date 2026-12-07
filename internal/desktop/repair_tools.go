package desktop

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
)

// RepairRedeemArgs name the exact current link the operator confirmed.
// The other operator opens a repair invitation naming this node, not an
// ordinary invitation. A displaced pairing's history stays readable.
type RepairRedeemArgs struct {
	Contact     string `json:"contact" jsonschema:"Full identity key of the machine whose pairing the operator explicitly chose to repair"`
	Confirm     string `json:"confirm" jsonschema:"The same full identity key after the operator confirms replacing that pairing"`
	Epoch       int64  `json:"epoch" jsonschema:"Current pairing_epoch from pair_status when the operator confirmed"`
	Destination string `json:"destination,omitempty" jsonschema:"The other machine's HOST:PORT; empty with link"`
	Code        string `json:"code,omitempty" jsonschema:"The invitation code; empty with link"`
	Link        string `json:"link,omitempty" jsonschema:"Reserved: repair invitations currently use address and code"`
	Name        string `json:"name,omitempty" jsonschema:"The name to pair under; this node's name if empty"`
}

func addRepairTool(s *mcp.Server, n *Node) {
	yes := true
	mcp.AddTool(s, &mcp.Tool{Name: "pair_repair_redeem",
		Description: "Repair the exact pairing explicitly confirmed by the operator, to establish a direct pairing with that machine. This can retire the prior pairing and end its queued work, but keeps its history. Ask the other operator to open a repair invitation naming this machine. Never use this to replace a pairing without the operator's confirmation of the displayed full key and epoch. Never repeat the code or link back.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &yes}},
		func(ctx context.Context, _ *mcp.CallToolRequest, args RepairRedeemArgs) (*mcp.CallToolResult, RedeemResult, error) {
			join, err := n.repairRedeem(ctx, args)
			return nil, RedeemResult{Join: join, InboxNotice: n.freshNotice(ctx)}, err
		})
}

func (n *Node) repairRedeem(ctx context.Context, args RepairRedeemArgs) (protocol.PairingJoinView, error) {
	if err := args.validate(); err != nil {
		return protocol.PairingJoinView{}, err
	}
	if err := n.confirmRepair(ctx, args); err != nil {
		return protocol.PairingJoinView{}, err
	}
	return n.redeemPinned(ctx, RedeemArgs{Destination: args.Destination, Code: args.Code, Name: args.Name}, args.Contact)
}

func (a RepairRedeemArgs) validate() error {
	if a.Link != "" {
		return errors.New("repair needs the address and code from a repair invitation; ordinary invite links do not declare that repair")
	}
	if peer.ValidIdentityKey(a.Contact) != nil {
		return errors.New("repair requires the operator's confirmed full identity key")
	}
	if a.Confirm != a.Contact || a.Epoch <= 0 {
		return errors.New("repair requires the operator's confirmed identity key and current pairing epoch")
	}
	return nil
}

func (n *Node) confirmRepair(ctx context.Context, args RepairRedeemArgs) error {
	snap, err := n.pairing(ctx)
	if err != nil {
		return err
	}
	if !snap.RepairAvailable {
		return errors.New("the running Pairtask agent does not support repair; update it first; nothing changed")
	}
	return checkRepairEpoch(snap.Contacts, args)
}

func checkRepairEpoch(contacts []protocol.PairingContactView, args RepairRedeemArgs) error {
	for _, contact := range contacts {
		if contact.IdentityKey != args.Contact {
			continue
		}
		if contact.PairingEpoch != args.Epoch {
			return errors.New("the pairing changed since confirmation; review its current identity and epoch before repairing")
		}
		return nil
	}
	return errors.New("the confirmed machine is no longer listed; check pair_status before repairing")
}
