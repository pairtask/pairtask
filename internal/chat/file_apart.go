package chat

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strconv"

	"github.com/pairtask/pairtask/internal/filexfer"
)

// A chat in the secured container reads that container's disk: the folders
// of the person's Mac and the agents' /workspace aren't there, whatever the
// path's spelling (#721). Those files are sent by an agent, which can reach
// them, through the usual approval.

const fileApartNote = "this lists only the chat's own container, not your Mac or your agents' folders; ask an agent to send from there"

// pathNote is what a bare /file send says to type.
func (m *Model) pathNote() string {
	if m.opts.FilesApart {
		return fileApartNote
	}
	return filePathNote
}

// sendProblem is err, or for a file that isn't on this chat's own disk why
// that may be, and the way to send it.
func (m *Model) sendProblem(err error, path string) error {
	if !m.opts.FilesApart || !fileMissing(err) {
		return err
	}
	return errors.New("no " + strconv.Quote(filepath.Base(path)) + " here: this chat can't see your Mac's or your agents' files. Ask an agent to send it")
}

// fileMissing: the file itself isn't there; a missing broker socket is
// another problem.
func fileMissing(err error) bool {
	var open *filexfer.OpenError
	return errors.As(err, &open) && errors.Is(open, fs.ErrNotExist)
}
