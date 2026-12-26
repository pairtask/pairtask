package chat

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/filexfer"
	"github.com/pairtask/pairtask/internal/protocol"
)

// notHere is what opening a file that isn't there answers.
func notHere(path string) error {
	return &filexfer.OpenError{Err: &fs.PathError{Op: "open", Path: path, Err: fs.ErrNotExist}}
}

// In a container of its own the chat can't reach the Mac's or the agents'
// files, and says so with the way out (#721).
func TestFileSendInItsOwnContainerSaysWhoseFilesItSees(t *testing.T) {
	c := newFileTyping(t)
	c.m.opts.FilesApart = true
	c.line("file ")
	c.pick("send")
	c.held(c.enter())
	c.says(fileApartNote)

	c.f.err = notHere("/workspace/shot 1.png")
	c.line("file send /workspace/shot 1.png")
	c.settle(c.enter())
	c.says(`/file: no "shot 1.png" here: this chat can't see your Mac's or your agents' files. Ask an agent to send it`)
}

func TestFileSendProblemsKeepTheirReasonOtherwise(t *testing.T) {
	missing := notHere("/x")
	denied := &filexfer.OpenError{Err: &fs.PathError{Op: "open", Path: "/x", Err: fs.ErrPermission}}
	for name, tc := range map[string]struct {
		apart bool
		err   error
	}{
		"a missing file where the chat shares the disk": {false, missing},
		"a file it may not read":                        {true, denied},
		"a refusal by the broker":                       {true, errors.New("too large")},
		"no problem":                                    {true, nil},
	} {
		c := newFileTyping(t)
		c.m.opts.FilesApart = tc.apart
		if got := c.m.sendProblem(tc.err, "/x"); got != tc.err {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A file's name is shown quoted, so it can't draw over the chat.
func TestAMissingFilesNameIsQuoted(t *testing.T) {
	c := newFileTyping(t)
	c.m.opts.FilesApart = true
	got := c.m.sendProblem(notHere("/a/x"), "/a/\x1b[2Jx.png").Error()
	if strings.Contains(got, "\x1b") {
		t.Fatalf("raw control bytes in %q", got)
	}
}

// The broker's socket can be missing too: only the file's own absence is
// put down to the container.
func TestAMissingBrokerSocketIsNotAMissingFile(t *testing.T) {
	c := newFileTyping(t)
	c.m.opts.FilesApart = true
	dir := t.TempDir()
	present := filepath.Join(dir, "present.txt")
	if err := os.WriteFile(present, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	sock := filexfer.Socket(filepath.Join(dir, "none.sock"))
	offer := func(path string) error {
		_, err := sock.Offer(t.Context(), filexfer.Offer{Path: path}, func(protocol.Message) string { return "seal" })
		return err
	}
	noBroker := offer(present)
	if !errors.Is(noBroker, fs.ErrNotExist) {
		t.Fatalf("the missing socket answers %v", noBroker)
	}
	if got := c.m.sendProblem(noBroker, present); got != noBroker {
		t.Errorf("a missing socket reads %q", got)
	}
	absent := filepath.Join(dir, "absent.txt")
	if got := c.m.sendProblem(offer(absent), absent); !strings.HasPrefix(got.Error(), `no "absent.txt" here`) {
		t.Errorf("a missing file reads %q", got)
	}
}
