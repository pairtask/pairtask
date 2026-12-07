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
	contact := repairContact(t, f)
	code := openRepairInvitation(t, f)
	redeemConfirmedRepair(t, f, contact, code)
	acceptPendingRepair(t, f)
	awaitDirectReplacement(t, f, contact)
}

func repairContact(t *testing.T, f *desktopMCPFixture) protocol.PairingContactView {
	t.Helper()
	var old desktop.StatusResult
	decodeDesktopMCP(t, desktopTool(t, f.client, "pair_status", map[string]any{}), &old)
	if !old.RepairAvailable || len(old.Contacts) != 1 {
		t.Fatalf("repair unavailable or no contact: %+v", old)
	}
	return old.Contacts[0]
}

func openRepairInvitation(t *testing.T, f *desktopMCPFixture) string {
	t.Helper()
	inv := f.b.call(t, protocol.Message{Type: protocol.TypeOperatorPairing, PairingOp: protocol.PairingOpOpen, PairingRepair: f.identity})
	if inv.PairingResult == nil || inv.PairingResult.Invitation == nil {
		t.Fatal("repair invitation not opened")
	}
	code := inv.PairingResult.Invitation.Code
	if code == "" {
		t.Fatal("repair invitation has no code")
	}
	return code
}

func redeemConfirmedRepair(t *testing.T, f *desktopMCPFixture, c protocol.PairingContactView, code string) {
	t.Helper()
	result := desktopTool(t, f.client, "pair_repair_redeem", desktop.RepairRedeemArgs{
		Contact: c.IdentityKey, Confirm: c.IdentityKey, Epoch: c.PairingEpoch, Destination: f.b.destination, Code: code,
	})
	assertCodeNotEchoed(t, result, code)
	var joined desktop.RedeemResult
	decodeDesktopMCP(t, result, &joined)
	if joined.Join.OperationID == "" {
		t.Fatal("repair did not start")
	}
}

func acceptPendingRepair(t *testing.T, f *desktopMCPFixture) {
	t.Helper()
	var op string
	awaitDesktop(t, "inviter sees its pending repair", func() bool {
		status := f.b.call(t, protocol.Message{Type: protocol.TypeOperatorPairing, PairingOp: protocol.PairingOpStatus})
		op = pendingRepair(status.PairingResult, f.identity)
		return op != ""
	})
	f.b.call(t, protocol.Message{Type: protocol.TypeOperatorPairing, PairingOp: protocol.PairingOpAccept, PairingTarget: f.identity, PairingOperation: op})
}

func pendingRepair(s *protocol.PairingSnapshot, identity string) string {
	for _, req := range s.Requests {
		if req.IdentityKey != identity {
			continue
		}
		if req.Kind == "repair" && req.State == "pending_acceptance" {
			return req.OperationID
		}
	}
	return ""
}

func awaitDirectReplacement(t *testing.T, f *desktopMCPFixture, old protocol.PairingContactView) {
	t.Helper()
	awaitDesktop(t, "paired with confirmed replacement epoch", func() bool {
		var status desktop.StatusResult
		decodeDesktopMCP(t, desktopTool(t, f.client, "pair_status", map[string]any{}), &status)
		return hasDirectReplacement(status, old)
	})
}

func hasDirectReplacement(status desktop.StatusResult, old protocol.PairingContactView) bool {
	for _, c := range status.Contacts {
		if c.IdentityKey == old.IdentityKey {
			return c.Confirmed && !c.SpaceManaged && c.PairingEpoch > old.PairingEpoch
		}
	}
	return false
}
