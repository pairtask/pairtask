//go:build linux

package main

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/protocol"
)

type checkAnswer struct {
	Contact      string                     `json:"contact"`
	Reached      bool                       `json:"reached"`
	Problem      string                     `json:"problem"`
	Shared       []string                   `json:"shared"`
	ReviewGrants []protocol.ReviewGrantView `json:"review_grants"`
}

// Check connection (Siamion, 2026-12-10) on real paired nodes: the machine
// is reached now, and the answer carries what this Mac shares with it and
// the review permissions it grants it, read again, with nothing changed.
func TestDesktopCheckConnectionReachesAndRereads(t *testing.T) {
	f := newDesktopMCPFixture(t)
	f.redeem(t)
	connectMacAgent(t, f.dir, "reviewer").Close()
	f.shareOK(t, true, []string{"reviewer"}, []string{"reviewer"})
	grant := protocol.ReviewGrantView{Agent: "reviewer", Mode: "ask", Publish: true}
	setDesktopReviewGrant(t, f, grant)
	var out checkAnswer
	decodeDesktopMCP(t, desktopTool(t, f.client, "check_connection", map[string]any{"contact": f.bIdentity}), &out)
	if out.Contact != f.bIdentity {
		t.Fatalf("checked the wrong machine: %+v", out)
	}
	if !out.Reached || out.Problem != "" {
		t.Fatalf("check: %+v, want reached with no problem", out)
	}
	if !slices.Equal(out.Shared, []string{"reviewer"}) || !slices.Equal(out.ReviewGrants, []protocol.ReviewGrantView{grant}) {
		t.Fatalf("check reread: shared %v grants %v", out.Shared, out.ReviewGrants)
	}
	checkDesktopReviewGrants(t, f, []protocol.ReviewGrantView{grant}) // nothing changed
	if shared := f.inbox(t).Conversations[0].Shared; !slices.Equal(shared, []string{"reviewer"}) {
		t.Fatalf("check changed sharing: %v", shared)
	}
}

func TestDesktopCheckConnectionRefusesAnUnknownMachine(t *testing.T) {
	f := newDesktopMCPFixture(t)
	f.redeem(t)
	result, err := f.client.CallTool(context.Background(), &mcp.CallToolParams{Name: "check_connection",
		Arguments: map[string]any{"contact": "sha256:" + strings.Repeat("0", 64)}})
	if err != nil || !result.IsError {
		t.Fatalf("unknown machine: %+v %v", result, err)
	}
}
