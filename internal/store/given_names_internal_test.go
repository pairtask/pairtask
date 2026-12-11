package store

import (
	"context"
	"maps"
	"path/filepath"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/space"
)

// Central names are kept by space: one the Pairbook lists is set or, when
// empty, removed; one it doesn't mention stays while its machine is in the
// space's map; and all go with the pin.
func TestGivenNamesFollowTheirSpace(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "given.db"))
	labelOK(t, err)
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	const id, other = "0123456789abcdef0123456789abcdef", "fedcba9876543210fedcba9876543210"
	shown := map[string]bool{"a": true, "b": true}
	labelOK(t, s.KeepGivenNames(ctx, id, map[string]string{"a": "Early"}, shown))
	if names, _ := s.GivenNames(ctx); len(names) != 0 {
		t.Fatalf("an unpinned space kept names: %v", names)
	}
	for _, space := range []space.Pin{{Space: id}, {Space: other}} {
		space.Owner, space.Base, space.JoinedAt = "sha256:aa", "https://pairbook.example", time.Now()
		labelOK(t, s.PinSpace(ctx, space))
	}
	labelOK(t, s.KeepGivenNames(ctx, other, map[string]string{"a": "Elsewhere"}, shown))
	for _, step := range []struct {
		listed map[string]string
		shown  map[string]bool
		want   map[string]string
	}{
		{map[string]string{"a": "Studio", "b": "Laptop"}, shown, map[string]string{"a": "Studio", "b": "Laptop"}},
		{map[string]string{"a": "Studio 2"}, shown, map[string]string{"a": "Studio 2", "b": "Laptop"}},
		{map[string]string{"a": "", "b": "Laptop"}, shown, map[string]string{"b": "Laptop"}},
		{nil, map[string]bool{"a": true}, nil},
	} {
		labelOK(t, s.KeepGivenNames(ctx, id, step.listed, step.shown))
		names, err := s.GivenNames(ctx)
		labelOK(t, err)
		if !maps.Equal(names[id], step.want) || names[other]["a"] != "Elsewhere" {
			t.Fatalf("after %v: %v", step.listed, names)
		}
	}
	labelOK(t, s.UnpinSpace(ctx, other))
	if names, _ := s.GivenNames(ctx); len(names) != 0 {
		t.Fatalf("names outlived their pin: %v", names)
	}
}
