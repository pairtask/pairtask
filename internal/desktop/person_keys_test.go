package desktop

import (
	"bytes"
	"errors"
	"os"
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
			keys[i], errs[i] = personPublic(dir)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	for i, key := range keys {
		if !bytes.Equal(key, keys[0]) {
			t.Fatalf("starter %d has another key", i)
		}
	}
}

// personPublic is the person key first use gives a starter.
func personPublic(dir string) ([]byte, error) {
	k, err := EnsurePersonKeys(dir)
	if err != nil {
		return nil, err
	}
	return k.PersonPublic(), nil
}

// Keys that aren't the anchor's own are refused, and the anchor stays.
func TestPersonKeysUnderAnotherAnchorAreRefused(t *testing.T) {
	dir := filepath.Join(t.TempDir(), PersonDir)
	if _, err := EnsurePersonKeys(dir); err != nil {
		t.Fatal(err)
	}
	anchor, err := os.ReadFile(filepath.Join(dir, "anchor.bin"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"person.key", "device.key"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := personkey.Create(dir); err != nil { // other keys, put there by hand
		t.Fatal(err)
	}
	if _, err := EnsurePersonKeys(dir); !errors.Is(err, personkey.ErrAnchorInvalid) {
		t.Fatalf("other keys under the old anchor: %v", err)
	}
	if now, _ := os.ReadFile(filepath.Join(dir, "anchor.bin")); !bytes.Equal(now, anchor) {
		t.Fatal("the anchor was replaced")
	}
}

// Lost keys say so, in words the person can act on.
func TestLostPersonKeysSayWhatToDo(t *testing.T) {
	dir := filepath.Join(t.TempDir(), PersonDir)
	if _, err := EnsurePersonKeys(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"person.key", "device.key"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := EnsurePersonKeys(dir); !errors.Is(err, ErrPersonKeysLost) {
		t.Fatalf("err %v", err)
	}
}
