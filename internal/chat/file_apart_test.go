package chat

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
)

// In a container of its own the chat can't reach the Mac's or the agents'
// files, and says so with the way out (#721).
func TestFileSendInItsOwnContainerSaysWhoseFilesItSees(t *testing.T) {
	c := newFileTyping(t)
	c.m.opts.FilesApart = true
	c.line("file ")
	c.pick("send")
	c.held(c.enter())
	c.says(fileApartNote)

	missing := &fs.PathError{Op: "open", Path: "/workspace/shot 1.png", Err: fs.ErrNotExist}
	c.f.err = missing
	c.line("file send /workspace/shot 1.png")
	c.settle(c.enter())
	c.says(`/file: no "shot 1.png" here: this chat can't see your Mac's or your agents' files. Ask an agent to send it`)
}

func TestFileSendProblemsKeepTheirReasonOtherwise(t *testing.T) {
	missing := &fs.PathError{Op: "open", Path: "/x", Err: fs.ErrNotExist}
	denied := &fs.PathError{Op: "open", Path: "/x", Err: fs.ErrPermission}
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
	got := c.m.sendProblem(fs.ErrNotExist, "/a/\x1b[2Jx.png").Error()
	if strings.Contains(got, "\x1b") {
		t.Fatalf("raw control bytes in %q", got)
	}
}
