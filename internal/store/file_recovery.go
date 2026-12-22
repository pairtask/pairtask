package store

import (
	"errors"
	"log"
	"os"

	"golang.org/x/sys/unix"
)

// Older brokers left some directories at 0600 under the service umask. A new
// download would repair the ones it uses, but collection and reads can
// happen first. Visit only directories that already exist, parent first.
func recoverFileDirs(path string) string {
	dir := filesDirOf(path)
	if dir == "" {
		return ""
	}
	root, err := openFileDir(unix.AT_FDCWD, dir)
	if err != nil {
		return unavailableFileDir("root")
	}
	if root == nil {
		return dir
	}
	defer root.Close()
	for _, name := range []string{outboxDir, partialDir, inboxDir, stagingDir} {
		child, err := openFileDir(int(root.Fd()), name)
		if err != nil {
			return unavailableFileDir(name)
		}
		if child != nil {
			child.Close()
		}
	}
	return dir
}

// Keep messaging available. An empty path disables file access, including
// the collector, until the broker next opens the store. Only a fixed
// directory name goes in the log, never a path or a file name.
func unavailableFileDir(name string) string {
	log.Printf("store: file storage unavailable (%s). Messaging will continue.", name)
	return ""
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
	if err == nil && info.Mode().Perm() == 0o600 {
		err = f.Chmod(0o700)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
