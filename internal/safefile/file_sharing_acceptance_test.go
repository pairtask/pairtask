package safefile_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pairtask/pairtask/internal/safefile"
)

func checkSave(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestFilesSurfaceRelativeSave(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "agent")
	checkSave(t, os.MkdirAll(filepath.Join(root, "real"), 0700))
	checkSave(t, os.Symlink(base, filepath.Join(root, "link")))
	checkSave(t, os.Symlink(base, filepath.Join(root, "real", "link")))
	checkSave(t, os.WriteFile(filepath.Join(root, "keep"), []byte("existing"), 0600))
	for _, rel := range []string{"", ".", "..", "../escape", filepath.Join(base, "absolute"), "real/../escape", "real//bad", "link/out", "real/link/out", "keep"} {
		if h, err := safefile.CreateUnder(root, rel); err == nil {
			h.Close()
			t.Fatalf("accepted unsafe path %q", rel)
		}
	}
	got, err := os.ReadFile(filepath.Join(root, "keep"))
	checkSave(t, err)
	if string(got) != "existing" {
		t.Fatal("existing file changed")
	}
	h, err := safefile.CreateUnder(root, "real/résumé.dat")
	checkSave(t, err)
	defer h.Close()
	info, err := h.Stat()
	checkSave(t, err)
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode %v", info.Mode())
	}
}

func TestFilesSurfaceCleanupAfterRename(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "original")
	moved := filepath.Join(base, "moved")
	checkSave(t, os.Mkdir(dir, 0700))
	dest := filepath.Join(dir, "target")
	out, err := safefile.CreateNew(dest)
	checkSave(t, err)
	checkSave(t, os.Rename(dir, moved))
	checkSave(t, os.Mkdir(dir, 0700))
	checkSave(t, os.WriteFile(dest, []byte("unrelated"), 0600))
	src, err := os.Open(base)
	checkSave(t, err)
	defer src.Close()
	if err := safefile.Copy(out, src); err == nil {
		t.Fatal("reading directory unexpectedly succeeded")
	}
	data, err := os.ReadFile(dest)
	if err != nil || string(data) != "unrelated" {
		t.Errorf("cleanup changed unrelated file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(moved, "target")); !os.IsNotExist(err) {
		t.Errorf("partial file remains: %v", err)
	}
}

func TestFilesSurfaceCleanupAfterReplacement(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "target")
	out, err := safefile.CreateNew(dest)
	checkSave(t, err)
	checkSave(t, os.Rename(dest, filepath.Join(dir, "moved")))
	checkSave(t, os.WriteFile(dest, []byte("replacement"), 0600))
	out.Abort()
	data, err := os.ReadFile(dest)
	checkSave(t, err)
	if string(data) != "replacement" {
		t.Fatal("cleanup changed the replacement")
	}
}
