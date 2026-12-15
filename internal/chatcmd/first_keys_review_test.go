package chatcmd

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"github.com/pairtask/pairtask/internal/personkey"
)

// Desktop must not silently proceed unsigned if no keys can be loaded
// immediately after creation, even when the error is ErrNoKeys.
func TestFirstKeysMissingAfterCreation(t *testing.T) {
	for _, failure := range []error{nil, personkey.ErrNoKeys} {
		l := launchWith("", filepath.Join(t.TempDir(), "keys"))
		l.MakeKeys = func() error { return failure }
		var log bytes.Buffer
		if _, err := l.sealer(context.Background(), &log); err == nil {
			t.Errorf("started unsigned after key failure %v: %s", failure, log.String())
		}
	}
}
