package filexfer

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestTransferNumberedSave(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, "notes.txt")
	checkTransfer(t, os.WriteFile(original, []byte("keep"), 0600))
	checkTransfer(t, os.Symlink(filepath.Join(dir, "absent"), filepath.Join(dir, "notes (2).txt")))
	got, err := SavePath(dir, "../../notes.txt")
	checkTransfer(t, err)
	if got != filepath.Join(dir, "notes (3).txt") {
		t.Fatal(got)
	}
	for i := 3; i <= 99; i++ {
		checkTransfer(t, os.WriteFile(filepath.Join(dir, fmt.Sprintf("notes (%d).txt", i)), nil, 0600))
	}
	if path, err := SavePath(dir, "notes.txt"); err == nil {
		t.Fatalf("save beyond limit: %s", path)
	}
	b, err := os.ReadFile(original)
	checkTransfer(t, err)
	if string(b) != "keep" {
		t.Fatal("original changed")
	}
}
