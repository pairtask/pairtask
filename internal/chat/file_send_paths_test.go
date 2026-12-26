package chat

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// From a home with almost nothing in it, as a sandbox's is, any folder is
// reached by picks alone: up out of it, or from the top of the disk.
func TestFileSendPicksItsWayOutOfTheChatsFolder(t *testing.T) {
	root := sendFolder(t)
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(filepath.Join(home, "go"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Chdir(home)
	c := newFileTyping(t)
	c.line("file send ")
	c.offered("/", "~/", "../", "go/")
	c.pick("../")
	c.held(c.enter())
	c.lineIs("file send ../")
	c.offered("../../", "../ lead.txt", "../alpha.txt", "../Beta notes.txt", "../Beta plan.txt", "../home/", "../linked/", "../My Docs/")
	c.pick("../My Docs/")
	c.held(c.enter())
	c.offered("Docs/../", "Docs/deep/", "Docs/inner.txt")
	c.pick("Docs/inner.txt")
	c.held(c.enter())
	c.settle(c.enter())
	c.sent("../My Docs/inner.txt")

	top := newFileTyping(t)
	top.line("file send ")
	top.pick("/")
	top.held(top.enter())
	top.lineIs("file send /")
	if items := top.items(); slices.Contains(items, "/../") || len(items) == 0 {
		t.Fatalf("the top of the disk offers %v", items)
	}
	top.line("file send ~/al")
	top.offered() // a typed name lists matching entries only, here none
}

// "../" after a link to a folder lists what the send would open: the
// folder above the link's target, not the one the link sits in.
func TestFileSendUpFromALinkFollowsTheLink(t *testing.T) {
	root := t.TempDir()
	sendFile(t, filepath.Join(root, "here", "same.txt"))
	sendFile(t, filepath.Join(root, "there", "target", "x.txt"))
	sendFile(t, filepath.Join(root, "there", "same.txt"))
	if err := os.Symlink(filepath.Join(root, "there", "target"), filepath.Join(root, "here", "link")); err != nil {
		t.Fatal(err)
	}
	c := newFileTyping(t)
	c.line("file send " + root + "/here/link/../")
	c.offered(root+"/here/link/../../", root+"/here/link/../same.txt", root+"/here/link/../target/")
	c.pick(root + "/here/link/../same.txt")
	c.held(c.enter())
	c.settle(c.enter())
	c.sent(root + "/here/link/../same.txt")
}

// A path pasted or dragged in a shell's spelling, with its spaces escaped
// or in quotes, sends the file it names.
func TestFileSendTakesAShellSpelledPath(t *testing.T) {
	for _, typed := range []string{`/Beta\ notes.txt`, `'/Beta notes.txt'`} {
		dir := sendFolder(t)
		c := newFileTyping(t)
		line := "file send " + dir + typed
		if typed[0] == '\'' {
			line = "file send '" + dir + typed[1:]
		}
		c.line(line)
		c.settle(c.enter())
		c.sent(dir + "/Beta notes.txt")
	}
}

// When a file's name is the text exactly as typed, backslash and all, that
// file goes: the shell's spelling is read only when no such file exists.
func TestFileSendPrefersTheLiteralName(t *testing.T) {
	dir := t.TempDir()
	sendFile(t, filepath.Join(dir, `odd\ name.txt`))
	sendFile(t, filepath.Join(dir, "odd name.txt"))
	c := newFileTyping(t)
	c.line("file send " + dir + `/odd\ name.txt`)
	c.settle(c.enter())
	c.sent(dir + `/odd\ name.txt`)
}
