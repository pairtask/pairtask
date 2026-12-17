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
	if n.dir < 0 {
		return
	}
	var st unix.Stat_t
	if unix.Fstatat(n.dir, n.name, &st, unix.AT_SYMLINK_NOFOLLOW) != nil || uint64(st.Dev) != n.dev || uint64(st.Ino) != n.ino {
		return
	}
	unix.Unlinkat(n.dir, n.name, 0)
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
	if !filepath.IsAbs(dest) || filepath.Clean(dest) != dest || dest == string(filepath.Separator) {
		return nil, fmt.Errorf("%w: the destination must be a clean absolute path", ErrUnsafe)
	}
	root, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return create(root, strings.TrimPrefix(dest, "/"), true, dest)
}

// CreateUnder creates rel, a clean relative path inside dir, as a new
// file with mode 0600; it never leaves dir.
func CreateUnder(dir, rel string) (*New, error) {
	if rel == "" || filepath.IsAbs(rel) || filepath.Clean(rel) != rel || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return nil, fmt.Errorf("%w: the destination must be a clean relative path inside the working directory", ErrUnsafe)
	}
	anchor, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return create(anchor, rel, false, filepath.Join(dir, rel))
}

// create walks rel's directories from anchor, which it closes, and
// creates its last component. fromRoot: anchor is "/", where macOS's own
// aliases may be crossed.
func create(anchor int, rel string, fromRoot bool, name string) (*New, error) {
	parts := strings.Split(rel, "/")
	fd := anchor
	for i, part := range parts[:len(parts)-1] {
		next, err := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil && fromRoot && i == 0 && systemLink(fd, part) {
			next, err = unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
		}
		unix.Close(fd)
		if err != nil {
			return nil, fmt.Errorf("%w: %s: %v", ErrUnsafe, part, err)
		}
		fd = next
	}
	last := parts[len(parts)-1]
	nfd, err := unix.Openat(fd, last, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		unix.Close(fd)
		return nil, fmt.Errorf("%w: %v", ErrUnsafe, err)
	}
	var st unix.Stat_t
	if err := unix.Fstat(nfd, &st); err != nil {
		unix.Close(nfd)
		unix.Unlinkat(fd, last, 0)
		unix.Close(fd)
		return nil, err
	}
	return &New{File: os.NewFile(uintptr(nfd), name), dir: fd, name: last, dev: uint64(st.Dev), ino: uint64(st.Ino)}, nil
}

// systemLink: name, directly under the root, is one of systemLinks, owned
// by root and pointing exactly where macOS points it.
func systemLink(rootfd int, name string) bool {
	want, ok := systemLinks[name]
	if !ok {
		return false
	}
	var st unix.Stat_t
	if err := unix.Fstatat(rootfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil || st.Mode&unix.S_IFMT != unix.S_IFLNK || st.Uid != 0 {
		return false
	}
	buf := make([]byte, 64)
	n, err := unix.Readlinkat(rootfd, name, buf)
	return err == nil && strings.TrimPrefix(string(buf[:n]), "/") == want
}
