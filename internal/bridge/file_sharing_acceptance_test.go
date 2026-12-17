package bridge

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestFilesSurfaceMCPDiscovery(t *testing.T) {
	path, _ := startBroker(t)
	session := connectMCP(t, lazyAgent(t, path, "worker"))
	listed, err := session.ListTools(t.Context(), nil)
	requireNoError(t, err)
	counts := map[string]int{}
	for _, tool := range listed.Tools {
		counts[tool.Name]++
	}
	for _, name := range []string{"offer_file", "files", "save_file"} {
		if counts[name] != 1 {
			t.Errorf("%s registered %d times", name, counts[name])
		}
	}
	assertEqual(t, "discovery did not connect", *brokerStatus(t, path).ConnectedSessions, 0)
}

func TestFilesSurfaceMCPOldBroker(t *testing.T) {
	client, _ := pipeClient(t)
	client.protocolVersion = 36
	session := connectMCP(t, client)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "files", Arguments: map[string]any{}})
	requireNoError(t, err)
	data, err := json.Marshal(result.Content)
	requireNoError(t, err)
	if !result.IsError || !strings.Contains(strings.ToLower(string(data)), "unsupported") {
		t.Fatalf("expected local refusal for v36, got %s", data)
	}
}
