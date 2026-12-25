package chat

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPickerEscapedSpaceStaysWithFilename(t *testing.T) {
	dir := t.TempDir()
	sendFile(t, filepath.Join(dir, "notes"))
	sendFile(t, filepath.Join(dir, "notes @team"))
	c := newFileTyping(t)
	c.line("file send " + dir + "/notes\\ @team")
	c.settle(c.enter())
	if len(c.f.offers) == 0 {
		return
	}
	got := c.f.offers[0]
	if len(got.To) != 0 || got.Path != filepath.Join(dir, "notes @team") {
		t.Fatalf("sent %q to %q", filepath.Base(got.Path), got.To)
	}
}

func TestPickerUnmatchedBackslashNeverSelectsAnotherName(t *testing.T) {
	dir := t.TempDir()
	sendFile(t, filepath.Join(dir, "notes"))
	for _, frag := range []string{"notes\\", "no\\tes"} {
		c := newFileTyping(t)
		c.line("file send " + dir + "/" + frag)
		c.settle(c.enter())
		if len(c.f.offers) > 0 && filepath.Base(c.f.offers[0].Path) == "notes" {
			t.Errorf("%q became notes", frag)
		}
	}
}

func TestPickerLinkFollowedByLinkedFolder(t *testing.T) {
	home, project := filePickerSandbox(t)
	if err := os.Symlink(project, filepath.Join(home, "shortcut")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(project, filepath.Join(filepath.Dir(project), "photos")); err != nil {
		t.Skip(err)
	}
	c := newFileTyping(t)
	c.line("file send shortcut/../ph")
	if !slices.Contains(c.items(), "shortcut/../photos/") {
		t.Fatalf("got %q", c.items())
	}
	c.listOnly()
}

func TestPickerHomePrefixPreservesLinkParent(t *testing.T) {
	home, project := filePickerSandbox(t)
	if err := os.Symlink(project, filepath.Join(home, "shortcut")); err != nil {
		t.Skip(err)
	}
	sendFile(t, filepath.Join(filepath.Dir(project), "report.txt"))
	c := newFileTyping(t)
	c.line("file send ~/shortcut/../rep")
	c.pick("~/shortcut/../report.txt")
	c.held(c.enter())
	c.settle(c.enter())
	if len(c.f.offers) != 1 {
		t.Fatal("expected a single transfer")
	}
	got, err := filepath.EvalSymlinks(c.f.offers[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(filepath.Join(filepath.Dir(project), "report.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatal("home path changed the selected file")
	}
}
