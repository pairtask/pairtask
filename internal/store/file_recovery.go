package store

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// The secured broker's old umask left some directories at 0600. A new
// download would repair the ones it uses, but collection and reads can
// happen first. Visit only directories that already exist, parent first.
func recoverFileDirs(path string) error {
	dir := filesDirOf(path)
	if dir == "" {
		return nil
	}
	root, err := openFileDir(unix.AT_FDCWD, dir)
	if err != nil || root == nil {
		return err
	}
	defer root.Close()
	for _, name := range []string{outboxDir, partialDir, inboxDir, stagingDir} {
		child, err := openFileDir(int(root.Fd()), name)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if child != nil {
			child.Close()
		}
	}
	return nil
}

// Open and repair the same directory. Lookup of a child stays relative
// to the opened root. Neither level may be a symlink.
func openFileDir(parent int, name string) (*os.File, error) {
	fd, err := unix.Openat(parent, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), name)
	info, err := f.Stat()
	if err == nil && info.Mode().Perm() == 0600 {
		err = f.Chmod(0700)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
