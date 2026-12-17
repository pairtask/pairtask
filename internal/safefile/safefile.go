// Package safefile creates a new file without following any symlink on the
// way to it: each directory is opened one component at a time from an
// anchor, without following, and the file is created relative to the last
// handle, so nothing swapped in along the way is followed (#640).
package safefile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// ErrUnsafe is a path that goes through a symlink, leaves its anchor, or
// isn't a new file in a real directory.
var ErrUnsafe = errors.New("save only as a new file in a real directory, never through a symlink")

// systemLinks are the root-level symlinks a path may cross: macOS's own
// aliases into /private, and nothing else.
var systemLinks = map[string]string{"var": "private/var", "tmp": "private/tmp", "etc": "private/etc"}

// New is a file CreateNew or CreateUnder made, with the handle of the
// directory it is in: ended by Commit or Abort, both relative to that
// handle, so a directory renamed meanwhile changes nothing.
type New struct {
	*os.File
	dir      int
	name     string
	dev, ino uint64
}

// Commit syncs and closes the file; a failure removes it.
func (n *New) Commit() error {
	err := n.Sync()
	if cerr := n.File.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		n.unlink()
	}
	n.closeDir()
	return err
}

// Abort closes and removes the file.
func (n *New) Abort() {
	n.File.Close()
	n.unlink()
	n.closeDir()
}

// Close closes the file as written so far, and its directory handle.
func (n *New) Close() error {
	err := n.File.Close()
	n.closeDir()
	return err
}

// unlink removes the file it made, and nothing else: a name now holding
// another file, put there meanwhile, is left alone.
func (n *New) unlink() {
	if n.dir >= 0 && n.stillMine() {
		unix.Unlinkat(n.dir, n.name, 0)
	}
}

// stillMine: the name still holds the file it made.
func (n *New) stillMine() bool {
	var st unix.Stat_t
	if unix.Fstatat(n.dir, n.name, &st, unix.AT_SYMLINK_NOFOLLOW) != nil {
		return false
	}
	return uint64(st.Dev) == n.dev && uint64(st.Ino) == n.ino
}

func (n *New) closeDir() {
	if n.dir >= 0 {
		unix.Close(n.dir)
		n.dir = -1
	}
}

// Copy writes src into dst and commits it; on any failure dst is removed.
func Copy(dst *New, src io.Reader) error { return dst.CopyFrom(src) }

// CopyFrom writes src into n and commits it; on any failure n is removed.
func (n *New) CopyFrom(src io.Reader) error {
	if _, err := io.Copy(n.File, src); err != nil {
		n.Abort()
		return err
	}
	return n.Commit()
}

// CreateNew creates dest, a clean absolute path, as a new file with mode
// 0600.
func CreateNew(dest string) (*New, error) {
	if !cleanAbs(dest) {
		return nil, fmt.Errorf("%w: the destination must be a clean absolute path", ErrUnsafe)
	}
	root, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return walk{fd: root, aliases: true}.create(target{strings.TrimPrefix(dest, "/"), dest})
}

// CreateUnder creates rel, a clean relative path inside dir, as a new
// file with mode 0600; it never leaves dir.
func CreateUnder(dir, rel string) (*New, error) {
	if !cleanRel(rel) {
		return nil, fmt.Errorf("%w: the destination must be a clean relative path inside the working directory", ErrUnsafe)
	}
	anchor, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return walk{fd: anchor}.create(target{rel, filepath.Join(dir, rel)})
}

// cleanAbs: an absolute path, already clean, naming more than the root.
func cleanAbs(p string) bool {
	switch {
	case !filepath.IsAbs(p):
		return false
	case p == string(filepath.Separator):
		return false
	}
	return filepath.Clean(p) == p
}

// cleanRel: a relative path, already clean, that stays below its anchor.
func cleanRel(p string) bool {
	switch {
	case p == "", filepath.IsAbs(p):
		return false
	case p == ".", p == "..", strings.HasPrefix(p, "../"):
		return false
	}
	return filepath.Clean(p) == p
}

// target is a new file: rel, the path below the anchor, and name, what
// the file is called.
type target struct{ rel, name string }

// walk is a directory handle on the way to a new file. aliases: it is the
// root, where macOS's own aliases may be crossed, at the first step only.
type walk struct {
	fd      int
	aliases bool
}

// create walks t's directories, closing each handle it leaves, and
// creates its last component.
func (w walk) create(t target) (*New, error) {
	parts := strings.Split(t.rel, "/")
	for _, part := range parts[:len(parts)-1] {
		next, err := w.step(part)
		unix.Close(w.fd)
		if err != nil {
			return nil, fmt.Errorf("%w: %s: %v", ErrUnsafe, part, err)
		}
		w.fd, w.aliases = next, false
	}
	return w.newFile(target{parts[len(parts)-1], t.name})
}

// step opens the directory part below w without following a symlink, but
// for one of macOS's own aliases directly under the root.
func (w walk) step(part string) (int, error) {
	next, err := unix.Openat(w.fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err == nil {
		return next, nil
	}
	if !w.aliases {
		return next, err
	}
	if !systemLink(w.fd, part) {
		return next, err
	}
	return unix.Openat(w.fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
}

// newFile creates t.rel, one component, in w's directory, keeping the
// handle for Commit or Abort.
func (w walk) newFile(t target) (*New, error) {
	last := t.rel
	nfd, err := unix.Openat(w.fd, last, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		unix.Close(w.fd)
		return nil, fmt.Errorf("%w: %v", ErrUnsafe, err)
	}
	n := &New{File: os.NewFile(uintptr(nfd), t.name), dir: w.fd, name: last}
	var st unix.Stat_t
	if err := unix.Fstat(nfd, &st); err != nil {
		n.File.Close()
		unix.Unlinkat(w.fd, last, 0)
		n.closeDir()
		return nil, err
	}
	n.dev, n.ino = uint64(st.Dev), uint64(st.Ino)
	return n, nil
}

// systemLink: name, directly under the root, is one of systemLinks, owned
// by root and pointing exactly where macOS points it.
func systemLink(rootfd int, name string) bool {
	want, ok := systemLinks[name]
	if !ok || !rootOwnedLink(rootfd, name) {
		return false
	}
	buf := make([]byte, 64)
	n, err := unix.Readlinkat(rootfd, name, buf)
	return err == nil && strings.TrimPrefix(string(buf[:n]), "/") == want
}

func rootOwnedLink(dirfd int, name string) bool {
	var st unix.Stat_t
	if unix.Fstatat(dirfd, name, &st, unix.AT_SYMLINK_NOFOLLOW) != nil {
		return false
	}
	return st.Mode&unix.S_IFMT == unix.S_IFLNK && st.Uid == 0
}
