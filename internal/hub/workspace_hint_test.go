package hub

import (
	"context"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A name only an app shows is refused with the way out, not just the fact.
func TestAnUnknownWorkspaceNameTellsTheAgentWhereTheKeyIs(t *testing.T) {
	f := newAddressFixture(t)
	f.joined(t)
	_, err := f.h.store.ResolveWorkspace(context.Background(), "A name only the app shows")
	refusal := workspaceError(err)
	messageSyncEqual(t, refusal.code, protocol.ErrRecipientUnavailable)
	if !strings.Contains(refusal.detail, "call workspaces and send to the exact key") {
		t.Fatalf("refused with %q", refusal.detail)
	}
}
