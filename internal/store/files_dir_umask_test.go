//go:build unix

package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

// The secured broker runs with UMask=0117, which creates directories
// without their search bit. Its files directories must still come out
// 0700 and usable, and one an earlier version left 0600 is repaired.
func TestFilesDirUnderServiceUmask(t *testing.T) {
	const child = "PAIRTASK_FILES_UMASK_TEST"
	if os.Getenv(child) != "1" {
		runUmaskChild(t, child)
		return
	}
	// In a child process: the umask is the whole process's. The temporary
	// folders are made before it, as the broker's state folder is.
	fresh, broken, linked := t.TempDir(), t.TempDir(), t.TempDir()
	mask := syscall.Umask(0o117)
	defer syscall.Umask(mask)

	t.Run("fresh", func(t *testing.T) {
		usableFilesDir(t, filepath.Join(fresh, "broker.db.files"), stagingDir)
	})
	t.Run("parent left without its search bit", func(t *testing.T) {
		files := filepath.Join(broken, "broker.db.files")
		mustOK(t, os.Mkdir(files, 0o700))
		mustOK(t, os.Chmod(files, 0o600))
		usableFilesDir(t, files, outboxDir)
	})
	t.Run("a symlink is refused", func(t *testing.T) { symlinkedFilesDirRefused(t, linked) })
}

func runUmaskChild(t *testing.T, child string) {
	t.Helper()
	command := exec.Command(os.Args[0], "-test.run=^TestFilesDirUnderServiceUmask$")
	command.Env = append(os.Environ(), child+"=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("files directories under the service umask: %v\n%s", err, output)
	}
}

// symlinkedFilesDirRefused: a files directory that is a symlink is
// refused, and its target left as it was.
func symlinkedFilesDirRefused(t *testing.T, base string) {
	t.Helper()
	elsewhere := filepath.Join(base, "elsewhere")
	mustOK(t, os.Mkdir(elsewhere, 0o755))
	mustOK(t, os.Chmod(elsewhere, 0o755))
	files := filepath.Join(base, "broker.db.files")
	mustOK(t, os.Symlink(elsewhere, files))
	if _, err := (&PeerMessages{files: files}).filesDir(inboxDir); err == nil {
		t.Fatal("a symlinked files directory was used")
	}
	modeIs(t, elsewhere, 0o755)
}

// usableFilesDir: filesDir(name) under files gives a 0700 directory, in a
// 0700 parent, that takes a file.
func usableFilesDir(t *testing.T, files, name string) {
	t.Helper()
	dir, err := (&PeerMessages{files: files}).filesDir(name)
	mustOK(t, err)
	modeIs(t, files, 0o700)
	modeIs(t, dir, 0o700)
	mustOK(t, os.WriteFile(filepath.Join(dir, "probe"), []byte("x"), 0o600))
}

func modeIs(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	mustOK(t, err)
	if info.Mode().Perm() != want {
		t.Fatalf("%s is %v, not %v", path, info.Mode().Perm(), want)
	}
}

func mustOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
