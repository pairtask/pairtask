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

type reviewGrantAnswer struct {
	Contact string                     `json:"contact"`
	Grants  []protocol.ReviewGrantView `json:"grants"`
}

// Real paired nodes, real operator-side MCP, and the real persisted grant
// page, not a second Desktop review policy.
func TestDesktopReviewGrantSettingsRoundTrip(t *testing.T) {
	f := newDesktopMCPFixture(t)
	f.redeem(t)
	connectMacAgent(t, f.dir, "reviewer").Close()
	connectMacAgent(t, f.dir, "other").Close()
	f.shareOK(t, true, []string{"reviewer"}, []string{"reviewer"})
	checkDesktopReviewGrants(t, f, nil)
	setDesktopReviewGrant(t, f, protocol.ReviewGrantView{Agent: "reviewer", Mode: "ask", Publish: true})
	setDesktopReviewGrant(t, f, protocol.ReviewGrantView{Agent: "other", Mode: "auto", Publish: true, Formal: true})
	checkDesktopReviewGrants(t, f, []protocol.ReviewGrantView{
		{Agent: "other", Mode: "auto", Publish: true, Formal: true},
		{Agent: "reviewer", Mode: "ask", Publish: true},
	})
	setDesktopReviewGrant(t, f, protocol.ReviewGrantView{Agent: "reviewer", Mode: "auto"})
	checkDesktopReviewGrants(t, f, []protocol.ReviewGrantView{
		{Agent: "other", Mode: "auto", Publish: true, Formal: true},
		{Agent: "reviewer", Mode: "auto"},
	})
	setDesktopReviewGrant(t, f, protocol.ReviewGrantView{Agent: "reviewer", Mode: "off"})
	checkDesktopReviewGrants(t, f, []protocol.ReviewGrantView{{Agent: "other", Mode: "auto", Publish: true, Formal: true}})
	if shared := f.inbox(t).Conversations[0].Shared; !slices.Equal(shared, []string{"reviewer"}) {
		t.Fatalf("review changes mutated message sharing: %v", shared)
	}
}
func checkDesktopReviewGrants(t *testing.T, f *desktopMCPFixture, want []protocol.ReviewGrantView) {
	t.Helper()
	var read reviewGrantAnswer
	decodeDesktopMCP(t, desktopTool(t, f.client, "review_grants", map[string]any{"contact": f.bIdentity}), &read)
	if read.Contact != f.bIdentity || !slices.Equal(read.Grants, want) {
		t.Fatalf("grant read: %+v, want %v", read, want)
	}
	page := f.a.Call(context.Background(), protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpList, ContactKey: f.bIdentity}).ContactPage
	if page == nil || !slices.Equal(page.ReviewGrants, want) {
		t.Fatalf("broker page: %+v, want %v", page, want)
	}
}
func setDesktopReviewGrant(t *testing.T, f *desktopMCPFixture, want protocol.ReviewGrantView) {
	t.Helper()
	var out reviewGrantAnswer
	args := map[string]any{"contact": f.bIdentity, "agent": want.Agent, "mode": want.Mode, "publish": want.Publish, "formal": want.Formal}
	decodeDesktopMCP(t, desktopTool(t, f.client, "set_review_grant", args), &out)
	if out.Contact != f.bIdentity {
		t.Fatalf("changed wrong contact: %+v", out)
	}
	assertChangedGrant(t, out.Grants, want)
}

func assertChangedGrant(t *testing.T, grants []protocol.ReviewGrantView, want protocol.ReviewGrantView) {
	t.Helper()
	i := slices.IndexFunc(grants, func(g protocol.ReviewGrantView) bool { return g.Agent == want.Agent })
	if want.Mode == "off" {
		if i >= 0 {
			t.Fatalf("off retained a grant: %+v", grants[i])
		}
		return
	}
	if i < 0 {
		t.Fatalf("missing accepted grant: %v", grants)
	}
	if grants[i] != want {
		t.Fatalf("wrong changed grant: %+v, want %+v", grants[i], want)
	}
}

func TestDesktopReviewGrantRefusalsLeaveSettingsUnchanged(t *testing.T) {
	f := newDesktopMCPFixture(t)
	f.redeem(t)
	setDesktopReviewGrant(t, f, protocol.ReviewGrantView{Agent: "reviewer", Mode: "ask", Publish: true})
	for _, bad := range []map[string]any{
		{"contact": f.bIdentity, "agent": "*", "mode": "auto"},
		{"contact": f.bIdentity, "agent": "", "mode": "auto"},
		{"contact": f.bIdentity, "agent": "reviewer", "mode": "on"},
		{"contact": f.bIdentity, "agent": "reviewer", "mode": "auto", "formal": true, "publish": false},
		{"contact": "sha256:" + strings.Repeat("0", 64), "agent": "reviewer", "mode": "auto"},
	} {
		result, err := f.client.CallTool(context.Background(), &mcp.CallToolParams{Name: "set_review_grant", Arguments: bad})
		if err != nil || !result.IsError {
			t.Fatalf("bad request %+v: %+v %v", bad, result, err)
		}
	}
	checkDesktopReviewGrants(t, f, []protocol.ReviewGrantView{{Agent: "reviewer", Mode: "ask", Publish: true}})
}
