package enroll

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
)

const namedSpace = "0123456789abcdef0123456789abcdef"

func namedLink(base string) string {
	return space.OrgLink{Base: base, Space: namedSpace, Owner: "sha256:" + strings.Repeat("a", 64)}.String()
}

// namedFlow keeps an enrollment for the directory.example link and records
// every op it is asked.
func namedFlow(t *testing.T, link string) (*Flow, *[]string) {
	t.Helper()
	saves := Saves(t.TempDir())
	kept := Saved{Link: namedLink("https://directory.example"), Name: "My Mac", Enroll: protocol.SpaceEnroll{Space: namedSpace, Proved: true}}
	if err := saves.Save(kept); err != nil {
		t.Fatal(err)
	}
	var ops []string
	call := func(_ context.Context, r protocol.SpaceRequest) (*protocol.SpaceResult, error) {
		ops = append(ops, r.Op)
		return nil, errors.New("not answered here")
	}
	return &Flow{Call: call, Link: link, Saves: saves}, &ops
}

func TestBeginNamedResumesAKeptEnrollmentWithoutLookingUpAName(t *testing.T) {
	f, ops := namedFlow(t, namedLink("https://directory.example"))
	_, _ = f.BeginNamed(context.Background(), func(context.Context) (string, error) {
		t.Fatal("a kept enrollment looked up a fresh name")
		return "", nil
	})
	if !f.Resume {
		t.Fatal("the kept enrollment wasn't resumed")
	}
	if f.Name != "My Mac" {
		t.Fatalf("resumed as %q, not its kept name", f.Name)
	}
	if !slices.Equal(*ops, []string{protocol.SpaceOpMapEnrollState}) {
		t.Fatalf("ops %v, want only the enrollment state", *ops)
	}
}

func TestBeginNamedLooksUpTheNameForAFreshEnrollmentFirst(t *testing.T) {
	f, ops := namedFlow(t, namedLink("https://other.example"))
	refused := errors.New("no name")
	_, err := f.BeginNamed(context.Background(), func(context.Context) (string, error) { return "", refused })
	if !errors.Is(err, refused) {
		t.Fatalf("err %v, want the name lookup's", err)
	}
	if len(*ops) != 0 {
		t.Fatalf("ops %v: a fresh enrollment went out without its name", *ops)
	}
}
