package bridge

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestEveryServerAsksForTheSkillFirst: each server's initialize
// instructions open with loading the pairtask skill before the first call,
// and again after a resume or a context compaction. This checks the
// handshake only, not what a client keeps in context.
func TestEveryServerAsksForTheSkillFirst(t *testing.T) {
	path, _ := startBroker(t)
	for _, mode := range []string{"plain", "runtime", "manual channel", "automatic channel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			var instructions string
			if mode == "plain" {
				instructions = connectMCP(t, connectAgent(t, path, "skill-plain")).InitializeResult().Instructions
			} else {
				instructions = hostInstructionsFor(ctx, t, path, mode)
			}
			if !strings.HasPrefix(instructions, skillFirst) {
				t.Fatalf("%s instructions do not open with the skill: %.120q", mode, instructions)
			}
			for _, want := range []string{"load the pairtask skill", "after a resume", "context compaction", "set_role and status"} {
				if !strings.Contains(instructions, want) {
					t.Errorf("%s instructions omit %q", mode, want)
				}
			}
		})
	}
}

func hostInstructionsFor(ctx context.Context, t *testing.T, path, mode string) string {
	t.Helper()
	l := NewListener(ctx, lazyAgent(t, path, "skill-"+strings.ReplaceAll(mode, " ", "-")), nil)
	t.Cleanup(l.Close)
	server := NewHostMCP(l, mode != "runtime")
	if mode == "automatic channel" {
		server = NewAutoChannelMCP(l)
	}
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	requireNoError(t, err)
	t.Cleanup(func() { ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "skill-reader"}, nil).Connect(ctx, ct, nil)
	requireNoError(t, err)
	t.Cleanup(func() { cs.Close() })
	return cs.InitializeResult().Instructions
}
