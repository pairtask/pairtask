package hub

import (
	"context"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
)

func TestMapStatusCountsLocalListingsPerSpace(t *testing.T) {
	h := newTestHub(t)
	h.identity = addressPeer(t)
	ctx := context.Background()
	empty, listed := strings.Repeat("a", 32), strings.Repeat("b", 32)
	for _, id := range []string{empty, listed} {
		pin := space.Pin{Space: id, Owner: "sha256:aa", Base: "https://pairbook.example", JoinedAt: time.Now()}
		if err := h.store.PinSpace(ctx, pin); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.store.ShareInSpace(ctx, listed, "reviewer", time.Now()); err != nil {
		t.Fatal(err)
	}
	checkMapStatusCounts(t, h, map[string]int{empty: 0, listed: 1})
	if err := h.store.UnshareInSpace(ctx, listed, "reviewer"); err != nil {
		t.Fatal(err)
	}
	checkMapStatusCounts(t, h, map[string]int{empty: 0, listed: 0})
}

func checkMapStatusCounts(t *testing.T, h *Hub, want map[string]int) {
	t.Helper()
	status, err := h.mapStatus(context.Background(), protocol.SpaceRequest{})
	if err != nil || len(status.now.Maps) != len(want) {
		t.Fatalf("map status: %+v %v", status.now, err)
	}
	got := make(map[string]int, len(want))
	for _, st := range status.now.Maps {
		if st.ListedAgentCount == nil {
			t.Fatalf("map status for %s did not report a listing count", st.Space)
		}
		got[st.Space] = *st.ListedAgentCount
	}
	if !maps.Equal(got, want) {
		t.Fatalf("map status listing counts = %v, want %v", got, want)
	}
}
