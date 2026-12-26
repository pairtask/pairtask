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
	if refusal.code != protocol.ErrRecipientUnavailable || !strings.Contains(refusal.detail, "call workspaces") || !strings.Contains(refusal.detail, "exact key") {
		t.Fatalf("refused with %+v", refusal)
	}
}
