package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Simulate a database used under the secured broker's old 0117 umask.
// Startup must not depend on another offer or download to restore access.
func TestOpenRepairsLegacyFileDirectoriesBeforeCollection(t *testing.T) {
	db := filepath.Join(t.TempDir(), "broker.db")
	s, err := Open(db)
	mustOK(t, err)
	mustOK(t, s.Close())
	files := db + ".files"
	mustOK(t, os.Mkdir(files, 0700))
	for _, name := range []string{inboxDir, outboxDir, partialDir, stagingDir, "unrelated"} {
		dir := filepath.Join(files, name)
		mustOK(t, os.Mkdir(dir, 0700))
		mustOK(t, os.WriteFile(filepath.Join(dir, "kept"), []byte("original"), 0600))
		mustOK(t, os.Chmod(dir, 0600))
		t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
	}
	mustOK(t, os.Chmod(files, 0600))
	t.Cleanup(func() { _ = os.Chmod(files, 0700) })
	for range 2 {
		reopened, err := Open(db)
		mustOK(t, err)
		checkRecoveredFiles(t, files, reopened)
		mustOK(t, reopened.Close())
	}
}

func checkRecoveredFiles(t *testing.T, files string, s *Store) {
	t.Helper()
	modeIs(t, files, 0700)
	modeIs(t, filepath.Join(files, "unrelated"), 0600)
	mustOK(t, s.PeerMessages().Collect(t.Context(), time.Now()))
	for _, name := range []string{inboxDir, outboxDir, partialDir, stagingDir} {
		dir := filepath.Join(files, name)
		modeIs(t, dir, 0700)
		path := filepath.Join(dir, "kept")
		modeIs(t, path, 0600)
		data, err := os.ReadFile(path)
		mustOK(t, err)
		if string(data) != "original" {
			t.Errorf("changed file in %s", name)
		}
	}
}

func TestOpenDoesNotCreateFileDirectories(t *testing.T) {
	db := filepath.Join(t.TempDir(), "broker.db")
	files := db + ".files"
	s, err := Open(db)
	mustOK(t, err)
	mustOK(t, s.Close())
	if _, err := os.Lstat(files); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("new store created a file area: %v", err)
	}
	mustOK(t, os.Mkdir(files, 0600))
	s, err = Open(db)
	mustOK(t, err)
	mustOK(t, s.Close())
	modeIs(t, files, 0700)
	entries, err := os.ReadDir(files)
	mustOK(t, err)
	if len(entries) != 0 {
		t.Fatalf("empty file area gained %v", entries)
	}
}

func TestOpenRefusesLinksInFileDirectories(t *testing.T) {
	for _, level := range []string{"root", inboxDir, stagingDir, outboxDir, partialDir} {
		t.Run(level, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "broker.db")
			link := db + ".files"
			if level != "root" {
				mustOK(t, os.Mkdir(link, 0700))
				link = filepath.Join(link, level)
			}
			target := t.TempDir()
			mustOK(t, os.Chmod(target, 0600))
			mustOK(t, os.Symlink(target, link))
			s, err := Open(db)
			if err == nil {
				s.Close()
				t.Error("store would use a link for file collection")
			}
			modeIs(t, target, 0600)
		})
	}
}
