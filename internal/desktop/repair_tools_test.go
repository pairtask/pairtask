package desktop

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestRepairToolRefusesAnUnconfirmedOrMovedPairing(t *testing.T) {
	f := newIncrementalFixture(t)
	ctx := context.Background()
	client := desktopSpaceMCP(t, f.node)
	status := desktopSpaceTool(t, client, "pair_status", struct{}{})
	var snap StatusResult
	body, err := json.Marshal(status.StructuredContent)
	incrementalOK(t, err)
	incrementalOK(t, json.Unmarshal(body, &snap))
	desktopSpaceCheck(t, snap.RepairAvailable, "new broker did not advertise repair")
	contact := snap.Contacts[0]
	for _, args := range []RepairRedeemArgs{
		{Contact: contact.IdentityKey, Confirm: "", Epoch: contact.PairingEpoch, Destination: "host:7445", Code: "000000"},
		{Contact: contact.IdentityKey, Confirm: contact.IdentityKey, Epoch: contact.PairingEpoch + 1, Destination: "host:7445", Code: "000000"},
		{Contact: contact.IdentityKey[:12], Confirm: contact.IdentityKey[:12], Epoch: contact.PairingEpoch, Destination: "host:7445", Code: "000000"},
	} {
		out, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "pair_repair_redeem", Arguments: args})
		incrementalOK(t, err)
		desktopSpaceCheck(t, out.IsError, "repair accepted an unconfirmed or moved pairing")
	}
	after, err := f.node.pairing(ctx)
	incrementalOK(t, err)
	desktopSpaceCheck(t, len(after.Joins) == len(snap.Joins), "refused repair started a join")
	desktopSpaceCheck(t, after.Contacts[0].PairingEpoch == contact.PairingEpoch && after.Contacts[0].Confirmed, "refusal changed the pairing")
}
