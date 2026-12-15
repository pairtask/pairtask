package chatcmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/personkey"
)

func TestDesktopRejectsMismatchedAnchorBeforeRegistration(t *testing.T) {
	socket, _ := identityBroker(t)
	dir := filepath.Join(t.TempDir(), "person")
	if _, err := personkey.Create(dir); err != nil {
		t.Fatal(err)
	}
	if _, _, err := personkey.CreateAnchor(dir, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"person.key", "device.key"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := personkey.Create(dir); err != nil {
		t.Fatal(err)
	}
	l := launchWith(socket, dir)
	if seal, err := l.sealer(context.Background(), &bytes.Buffer{}); err == nil || seal != nil {
		t.Fatal("chat accepted unrelated keys under the original anchor")
	}
}
