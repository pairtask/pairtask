package chat

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Mirror the sandbox layout in a temporary directory. The chat starts
// in a home with a single visible folder and a hidden dotfile.
func filePickerSandbox(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home", "agent")
	project := filepath.Join(root, "workspace", "My Project")
	for _, name := range []string{filepath.Join(home, "go"), project} {
		if err := os.MkdirAll(name, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	sendFile(t, filepath.Join(home, ".config"))
	sendFile(t, filepath.Join(project, "notes for today.md"))
	t.Setenv("HOME", home)
	t.Chdir(home)
	return home, project
}

func TestPickerTypedPathOutsideHome(t *testing.T) {
	_, project := filePickerSandbox(t)
	c := newFileTyping(t)
	c.line("file send ")
	if slices.Contains(c.items(), ".config") {
		t.Fatal("dotfile leaked")
	}
	c.line("file send " + project + "/notes")
	c.pick("Project/notes for today.md")
	c.held(c.enter())
	c.lineIs("file send " + project + "/notes for today.md ")
	c.settle(c.enter())
	c.sent(filepath.Join(project, "notes for today.md"))
}

func TestPickerStartsWithWaysOutOfHome(t *testing.T) {
	filePickerSandbox(t)
	c := newFileTyping(t)
	c.line("file send ")
	c.offered("/", "~/", "../", "go/")
	c.pick("~/")
	c.tab()
	c.lineIs("file send ~/")
	c.offered("~/../", "~/go/")
	c.more("g")
	c.offered("~/go/")
	c.tab()
	c.offered("~/go/../")
	c.held(c.enter())
	c.listOnly()
}

func TestPickerRootHasNoParent(t *testing.T) {
	filePickerSandbox(t)
	c := newFileTyping(t)
	c.line("file send ")
	c.pick("/")
	c.held(c.enter())
	c.lineIs("file send /")
	for _, item := range c.items() {
		if slices.Contains([]string{"/../", "../", "/"}, item) {
			t.Fatal("root points to itself")
		}
	}
	c.listOnly()
}

// Going up through a directory link must list the same folder the file
// sender opens. Checking just the spelling would miss this case.
func TestPickerParentThroughDirectoryLink(t *testing.T) {
	home, project := filePickerSandbox(t)
	link := filepath.Join(home, "shortcut")
	if err := os.Symlink(project, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	target := filepath.Join(filepath.Dir(project), "report.txt")
	sendFile(t, target)
	c := newFileTyping(t)
	c.line("file send shortcut/../rep")
	c.pick("shortcut/../report.txt")
	c.held(c.enter())
	c.settle(c.enter())
	if len(c.f.offers) != 1 {
		t.Fatalf("got %d offers", len(c.f.offers))
	}
	path, err := filepath.EvalSymlinks(c.f.offers[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatal(err)
	}
	if path != want {
		t.Fatalf("picked %q, sent %q", want, path)
	}
}
