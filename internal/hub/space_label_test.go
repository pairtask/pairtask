package hub

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
)

// labelPairbook answers a label, or fails; nothing else is called.
type labelPairbook struct {
	space.MapDirectory
	label string
	err   error
}

func (p labelPairbook) Label(context.Context, space.Pin) (string, error) { return p.label, p.err }

// listedName is the name the space list shows for the one pinned space.
func listedName(t *testing.T, h *Hub) string {
	t.Helper()
	step, rerr := h.spaceList(context.Background(), protocol.SpaceRequest{})
	if rerr != nil || len(step.now.Pins) != 1 {
		t.Fatalf("space list: %+v %v", step.now, rerr)
	}
	return step.now.Pins[0].Name
}

// A refresh keeps the label the Pairbook gives (#515), and keeps the last
// one when the Pairbook can't answer or has none.
func TestSpaceRefreshKeepsTheLastLabel(t *testing.T) {
	h := newTestHub(t)
	h.identity = addressPeer(t)
	ctx := context.Background()
	pin := space.Pin{Space: "0123456789abcdef0123456789abcdef", Owner: "sha256:aa", Base: "https://pairbook.example", JoinedAt: time.Now()}
	if err := h.store.PinSpace(ctx, pin); err != nil {
		t.Fatal(err)
	}
	if got := listedName(t, h); got != "" {
		t.Fatalf("named %q before any label was read", got)
	}
	h.refreshLabel(ctx, labelPairbook{label: "Design"}, pin)
	if got := listedName(t, h); got != "Design" {
		t.Fatalf("named %q, want the Pairbook's label", got)
	}
	h.refreshLabel(ctx, labelPairbook{err: errors.New("unreachable")}, pin)
	h.refreshLabel(ctx, labelPairbook{label: ""}, pin)
	if got := listedName(t, h); got != "Design" {
		t.Fatalf("named %q after an outage, want the last label", got)
	}
}

// A rename shows on the next roster read (#515): a cached old name, then
// one read that returns the new one; an outage answers the cached one.
func TestRosterReadAnswersTheRenamedLabel(t *testing.T) {
	h := newTestHub(t)
	h.identity = addressPeer(t)
	ctx := context.Background()
	pin := space.Pin{Space: "0123456789abcdef0123456789abcdef", Owner: "sha256:aa", Base: "https://pairbook.example", JoinedAt: time.Now()}
	if err := h.store.PinSpace(ctx, pin); err != nil {
		t.Fatal(err)
	}
	h.refreshLabel(ctx, labelPairbook{label: "Engineering"}, pin)
	h.refreshLabel(ctx, labelPairbook{label: "Design"}, pin) // the roster read after the rename
	if got := h.keptLabel(ctx, pin.Space); got != "Design" {
		t.Fatalf("after one read the name is %q", got)
	}
	h.refreshLabel(ctx, labelPairbook{err: errors.New("unreachable")}, pin)
	if got := h.keptLabel(ctx, pin.Space); got != "Design" {
		t.Fatalf("an outage answers %q", got)
	}
}

// Chat can discover newly pinned spaces with a single local status read,
// without asking the directory for either membership or the name.
func TestMapStatusIncludesNamedPendingPin(t *testing.T) {
	h := newTestHub(t)
	h.identity = addressPeer(t)
	ctx := context.Background()
	pin := space.Pin{Space: "0123456789abcdef0123456789abcdef", Owner: "sha256:aa", Base: "https://pairbook.example", JoinedAt: time.Now()}
	if err := h.store.PinSpace(ctx, pin); err != nil {
		t.Fatal(err)
	}
	h.refreshLabel(ctx, labelPairbook{label: "Engineering"}, pin)
	step, rerr := h.mapStatus(ctx, protocol.SpaceRequest{})
	if rerr != nil {
		t.Fatalf("map status: %v", rerr)
	}
	if len(step.now.Pins) != 1 || len(step.now.Maps) != 1 {
		t.Fatalf("map status: %+v %v", step.now, rerr)
	}
	checkNamedPendingPin(t, pin, step.now.Pins[0], step.now.Maps[0])
}

func checkNamedPendingPin(t *testing.T, pin space.Pin, p protocol.SpacePin, m protocol.SpaceMapStatus) {
	t.Helper()
	if p.Space != pin.Space || p.Name != "Engineering" {
		t.Fatalf("pin: %+v", p)
	}
	if p.Directory != pin.Base {
		t.Fatalf("directory: %q", p.Directory)
	}
	if m.Space != pin.Space || m.State != "pending" {
		t.Fatalf("map: %+v", m)
	}
}
