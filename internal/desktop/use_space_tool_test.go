package desktop

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// pair_use_space is the app's Connect (pairtask#585): a refusal comes back
// with its code, so the app can say why, and changes nothing.
func TestUseSpaceToolRefusesWithItsCodeAndChangesNothing(t *testing.T) {
	f := newIncrementalFixture(t)
	ctx := context.Background()
	client := desktopSpaceMCP(t, f.node)
	status := desktopSpaceTool(t, client, "pair_status", struct{}{})
	var snap StatusResult
	body, err := json.Marshal(status.StructuredContent)
	incrementalOK(t, err)
	incrementalOK(t, json.Unmarshal(body, &snap))
	contact := snap.Contacts[0]
	for _, c := range []struct {
		args UseSpaceArgs
		code string
	}{
		{UseSpaceArgs{Contact: contact.IdentityKey, Epoch: contact.PairingEpoch + 1}, "epoch_moved"},
		{UseSpaceArgs{Contact: contact.IdentityKey, Epoch: contact.PairingEpoch}, "not_granted"}, // no space grants it here
	} {
		out, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "pair_use_space", Arguments: c.args})
		incrementalOK(t, err)
		desktopSpaceCheck(t, out.IsError, "use_space accepted %+v", c.args)
		text := out.Content[0].(*mcp.TextContent).Text
		desktopSpaceCheck(t, strings.Contains(text, c.code), "refusal %q lacks its code %s", text, c.code)
	}
	after, err := f.node.pairing(ctx)
	incrementalOK(t, err)
	desktopSpaceCheck(t, after.Contacts[0].PairingEpoch == contact.PairingEpoch && after.Contacts[0].Confirmed, "a refused connect changed the pairing")
}
