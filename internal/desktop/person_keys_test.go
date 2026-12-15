package desktop

import (
	"bytes"
	"path/filepath"
	"sync"
	"testing"

	"github.com/pairtask/pairtask/internal/personkey"
)

// #654: the keys are made on first use, with their anchor, and stay the
// same after.
func TestPersonKeysAreMadeOnFirstUseAndKept(t *testing.T) {
	dir := filepath.Join(t.TempDir(), PersonDir)
	if _, err := personkey.Load(dir); err == nil {
		t.Fatal("keys before first use")
	}
	first, err := EnsurePersonKeys(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Anchor(); err != nil {
		t.Fatalf("no anchor: %v", err)
	}
	again, err := EnsurePersonKeys(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first.PersonPublic(), again.PersonPublic()) {
		t.Fatal("a second use made another key")
	}
}

// The node and the terminal chat can both reach first use at once: each
// ends with the one key that was made.
func TestPersonKeysMadeOnceWhenTwoStartTogether(t *testing.T) {
	dir := filepath.Join(t.TempDir(), PersonDir)
	const starters = 8
	keys := make([][]byte, starters)
	errs := make([]error, starters)
	var wg sync.WaitGroup
	for i := range starters {
		wg.Add(1)
		go func() {
			defer wg.Done()
			k, err := EnsurePersonKeys(dir)
			if errs[i] = err; err == nil {
				keys[i] = k.PersonPublic()
			}
		}()
	}
	wg.Wait()
	for i := range starters {
		if errs[i] != nil {
			t.Fatalf("starter %d: %v", i, errs[i])
		}
		if !bytes.Equal(keys[i], keys[0]) {
			t.Fatalf("starter %d has another key", i)
		}
	}
}
