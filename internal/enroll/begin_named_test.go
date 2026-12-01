package enroll

import (
	"context"
	"errors"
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
	if !f.Resume || f.Name != "My Mac" || len(*ops) != 1 || (*ops)[0] != protocol.SpaceOpMapEnrollState {
		t.Fatalf("resume %v as %q, ops %v", f.Resume, f.Name, *ops)
	}
}

func TestBeginNamedLooksUpTheNameForAFreshEnrollmentFirst(t *testing.T) {
	f, ops := namedFlow(t, namedLink("https://other.example"))
	refused := errors.New("no name")
	_, err := f.BeginNamed(context.Background(), func(context.Context) (string, error) { return "", refused })
	if !errors.Is(err, refused) || len(*ops) != 0 {
		t.Fatalf("err %v, ops %v: a fresh enrollment went out without its name", err, *ops)
	}
}
