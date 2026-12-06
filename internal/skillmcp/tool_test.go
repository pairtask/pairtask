package skillmcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	skill "github.com/pairtask/pairtask/docs/skills/pairtask"
)

func TestSkillMCPReturnsCanonicalDocumentsOnly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := mcp.NewServer(&mcp.Implementation{Name: "skill-test"}, &mcp.ServerOptions{Instructions: Instructions})
	Add(s)
	a, b := mcp.NewInMemoryTransports()
	server, err := s.Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "reader"}, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if !strings.Contains(client.InitializeResult().Instructions, "pairtask_skill") {
		t.Fatal("MCP instructions don't explain how to read the skill")
	}
	for _, path := range []string{"", "references/managed.md", "references/manual.md", "references/operator.md", "references/sandbox.md"} {
		checkDocument(t, client, path)
	}
	res, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "pairtask_skill", Arguments: skillDocumentArgs{Document: "../SKILL.md"}})
	if err != nil || !res.IsError {
		t.Fatalf("outside document was accepted: %+v %v", res, err)
	}
}

func checkDocument(t *testing.T, client *mcp.ClientSession, path string) {
	t.Helper()
	res, err := client.CallTool(context.Background(), &mcp.CallToolParams{Name: "pairtask_skill", Arguments: skillDocumentArgs{Document: path}})
	if err != nil || res.IsError {
		t.Fatalf("read %s: %+v %v", path, res, err)
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var doc skillDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if path == "" {
		path = "SKILL.md"
	}
	want, err := skill.Read(path)
	if err != nil || doc.Document != path || doc.Content != string(want) {
		t.Fatalf("MCP document differs from canonical bundle: %s", path)
	}
}
