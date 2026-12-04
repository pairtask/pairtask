package hub

import (
	"context"
	"testing"

	"github.com/pairtask/pairtask/internal/space"
)

// The default readers are listed beside a space's shared agents, and
// vanish when the source lists none (the last session ended, or sharing
// this Mac's inbox was turned off).
func TestDefaultReadersAreListedBesideSharedAgents(t *testing.T) {
	h := newTestHub(t)
	ctx := context.Background()
	reader := space.Agent{Name: "Claude Desktop", Default: true, State: "connected"}
	readers := []space.Agent{reader}
	h.SetDefaultReaders(func() []space.Agent { return readers })
	got, err := h.listedAgents(ctx, hubSpaceID)
	messageWorkerOK(t, err)
	if len(got) != 1 || got[0] != reader {
		t.Fatalf("listed %+v, want only the reader", got)
	}
	readers = nil
	got, err = h.listedAgents(ctx, hubSpaceID)
	messageWorkerOK(t, err)
	if len(got) != 0 {
		t.Fatalf("listed %+v after the last session ended", got)
	}
	h.SetDefaultReaders(nil)
	if got := h.defaultReaders(); got != nil {
		t.Fatalf("no source, readers %+v", got)
	}
}
