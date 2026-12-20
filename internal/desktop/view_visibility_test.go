package desktop

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestDesktopViewIsPrivate pins the public tools, including any added under
// a different name. The window's view and its operator-only commands use
// separate routes. An ordinary MCP client must not be able to invoke them.
func TestDesktopViewIsPrivate(t *testing.T) {
	client := desktopSpaceMCP(t, &Node{cfg: Config{Dir: t.TempDir()}})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	var got []string
	for tool, err := range client.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, tool.Name)
	}
	slices.Sort(got)
	want := strings.Fields(`
  agents_status check_connection check_inbox invite_preview mark_read
  pair_address pair_allow pair_block pair_redeem pair_repair_redeem pair_resume pair_status pair_unpair pair_use_space
  pairbook_join pairbook_join_status pairbook_leave pairbook_members pairbook_name_machine pairbook_spaces pairtask_skill
  review_grants send set_name set_notifier set_paused set_review_grant share_agents space_join space_members wait_inbox whoami
 `)
	if !slices.Equal(got, want) {
		t.Fatalf("ordinary MCP tools changed, check the desktop-only boundary\ngot  %v\nwant %v", got, want)
	}

	// Check dispatch as well as advertisement. A handler that rejects the
	// arguments would already be reachable and must fail this check.
	for _, name := range []string{"view", "peer_view", "desktop_view", "view_action", "desktop_action", "person_keys", "rooms", "files"} {
		_, err := client.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: map[string]any{}})
		if err == nil || !strings.Contains(err.Error(), "unknown tool \""+name+"\"") {
			t.Errorf("%s must be unknown to agent clients, got %v", name, err)
		}
	}
}
