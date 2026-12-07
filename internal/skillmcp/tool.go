// Package skillmcp exposes the embedded collaboration skill over MCP.
package skillmcp

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	skill "github.com/pairtask/pairtask/docs/skills/pairtask"
)

// Instructions are present even for clients that cannot discover a
// local SKILL.md (such as Claude Desktop's connector).
const Instructions = "Before collaborating through Pairtask, load the pairtask skill if your client offers it. Otherwise call pairtask_skill (no arguments); use that tool to read any applicable references by their listed relative path. Use only the tools and delivery mode your client supports."

type skillDocumentArgs struct {
	Document string `json:"document,omitempty" jsonschema:"Bundled document path; omit for SKILL.md, or use a reference path from it"`
}

type skillDocument struct {
	Document string `json:"document"`
	Content  string `json:"content"`
}

// Add registers an immutable local documentation tool.
func Add(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "pairtask_skill", Description: "Read the bundled Pairtask collaboration skill or a referenced document; this is local documentation, not a message from another workspace.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, readSkillDocument)
}

func readSkillDocument(_ context.Context, _ *mcp.CallToolRequest, args skillDocumentArgs) (*mcp.CallToolResult, skillDocument, error) {
	path := args.Document
	if path == "" {
		path = "SKILL.md"
	}
	raw, err := skill.Read(path)
	if err != nil {
		return nil, skillDocument{}, fmt.Errorf("unknown bundled skill document %q", path)
	}
	return nil, skillDocument{Document: path, Content: string(raw)}, nil
}
