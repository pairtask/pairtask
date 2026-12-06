//go:build linux

package main

import (
	"testing"

	"github.com/pairtask/pairtask/internal/desktop"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestDesktopMCPAcceptanceExplicitRepair(t *testing.T) {
	f := newDesktopMCPFixture(t)
	f.redeem(t)
	var old desktop.StatusResult
	decodeDesktopMCP(t, desktopTool(t, f.client, "pair_status", map[string]any{}), &old)
	if !old.RepairAvailable || len(old.Contacts) != 1 {
		t.Fatalf("repair unavailable or no contact: %+v", old)
	}
	contact := old.Contacts[0]
	inv := f.b.call(t, protocol.Message{Type: protocol.TypeOperatorPairing, PairingOp: protocol.PairingOpOpen, PairingRepair: f.identity})
	if inv.PairingResult == nil || inv.PairingResult.Invitation == nil || inv.PairingResult.Invitation.Code == "" {
		t.Fatal("repair invitation not opened")
	}
	code := inv.PairingResult.Invitation.Code
	result := desktopTool(t, f.client, "pair_repair_redeem", desktop.RepairRedeemArgs{
		Contact: contact.IdentityKey, Confirm: contact.IdentityKey, Epoch: contact.PairingEpoch, Destination: f.b.destination, Code: code,
	})
	assertCodeNotEchoed(t, result, code)
	var joined desktop.RedeemResult
	decodeDesktopMCP(t, result, &joined)
	if joined.Join.OperationID == "" {
		t.Fatal("repair did not start")
	}
	var repairOp string
	awaitDesktop(t, "inviter sees its pending repair", func() bool {
		status := f.b.call(t, protocol.Message{Type: protocol.TypeOperatorPairing, PairingOp: protocol.PairingOpStatus})
		for _, req := range status.PairingResult.Requests {
			if req.IdentityKey == f.identity && req.Kind == "repair" && req.State == "pending_acceptance" {
				repairOp = req.OperationID
				return repairOp != ""
			}
		}
		return false
	})
	f.b.call(t, protocol.Message{Type: protocol.TypeOperatorPairing, PairingOp: protocol.PairingOpAccept, PairingTarget: f.identity, PairingOperation: repairOp})
	awaitDesktop(t, "paired with confirmed replacement epoch", func() bool {
		var status desktop.StatusResult
		decodeDesktopMCP(t, desktopTool(t, f.client, "pair_status", map[string]any{}), &status)
		for _, c := range status.Contacts {
			if c.IdentityKey == contact.IdentityKey && c.Confirmed && c.PairingEpoch > contact.PairingEpoch && !c.SpaceManaged {
				return true
			}
		}
		return false
	})
}
