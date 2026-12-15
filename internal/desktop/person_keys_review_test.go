package desktop

import (
	"os"
	"path/filepath"
	"testing"
)

// A surviving identity anchor is evidence of prior setup. Losing both
// keys must not silently install a different identity under that anchor.
func TestPersonKeysOrphanAnchor(t *testing.T) {
	dir := filepath.Join(t.TempDir(), PersonDir)
	if _, err := EnsurePersonKeys(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"person.key", "device.key"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := EnsurePersonKeys(dir); err == nil {
		t.Error("accepted replacement under old anchor")
	}
	for _, name := range []string{"person.key", "device.key"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("created replacement %s", name)
		}
	}
}
