package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/space"
)

// A label is kept only for a pinned space, changes only when it differs,
// and goes with the pin (#515).
func TestSpaceLabelsFollowTheirPins(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "labels.db"))
	labelOK(t, err)
	t.Cleanup(func() { _ = s.Close() })
	ctx, now := context.Background(), time.Now()
	id := "0123456789abcdef0123456789abcdef"
	if changed, err := s.KeepSpaceLabel(ctx, id, "Design", now); err != nil || changed {
		t.Fatalf("an unpinned space kept a label: %v %v", changed, err)
	}
	labelOK(t, s.PinSpace(ctx, space.Pin{Space: id, Owner: "sha256:aa", Base: "https://pairbook.example", JoinedAt: now}))
	for _, step := range []struct {
		label   string
		changed bool
	}{{"Design", true}, {"Design", false}, {"", false}, {"Product", true}} {
		changed, err := s.KeepSpaceLabel(ctx, id, step.label, now)
		labelOK(t, err)
		if changed != step.changed {
			t.Fatalf("keeping %q: changed %v", step.label, changed)
		}
	}
	labels, err := s.SpaceLabels(ctx)
	labelOK(t, err)
	if labels[id] != "Product" {
		t.Fatalf("labels %v", labels)
	}
	labelOK(t, s.UnpinSpace(ctx, id))
	if labels, _ := s.SpaceLabels(ctx); len(labels) != 0 {
		t.Fatalf("labels outlived their pin: %v", labels)
	}
}

func labelOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
