package skillmcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	skill "github.com/pairtask/pairtask/docs/skills/pairtask"
)

func skillClient(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := mcp.NewServer(&mcp.Implementation{Name: "skill-test"}, &mcp.ServerOptions{Instructions: Instructions})
	Add(s)
	a, b := mcp.NewInMemoryTransports()
	server, err := s.Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	client, err := mcp.NewClient(&mcp.Implementation{Name: "reader"}, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	return client
}

func TestSkillMCPReturnsCanonicalDocumentsOnly(t *testing.T) {
	client := skillClient(t)
	if !strings.Contains(client.InitializeResult().Instructions, "pairtask_skill") {
		t.Fatal("MCP instructions don't explain how to read the skill")
	}
	for _, path := range []string{"", "references/managed.md", "references/manual.md", "references/operator.md", "references/sandbox.md"} {
		checkDocument(t, client, path)
	}
}

func TestSkillMCPDoesNotReadHostFiles(t *testing.T) {
	client := skillClient(t)
	res, err := client.CallTool(context.Background(), &mcp.CallToolParams{Name: "pairtask_skill", Arguments: skillDocumentArgs{Document: "../SKILL.md"}})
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
	got := decodeDocument(t, res.StructuredContent)
	want := expectedDocument(t, path)
	if got != want {
		t.Fatalf("MCP document differs from canonical bundle: %s", path)
	}
}

func decodeDocument(t *testing.T, value any) skillDocument {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var doc skillDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func expectedDocument(t *testing.T, path string) skillDocument {
	t.Helper()
	if path == "" {
		path = "SKILL.md"
	}
	want, err := skill.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	return skillDocument{Document: path, Content: string(want)}
}
