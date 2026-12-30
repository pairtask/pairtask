package egress

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"syscall"
	"testing"
)

// A forwarder that is gone, with its socket left behind or not, isn't the
// destination's refusal: nothing was dialed.
func TestDialTellsAMissingForwarderFromARefusedDestination(t *testing.T) {
	stale := filepath.Join(t.TempDir(), "s")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: stale})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	ln.Close()
	for name, socket := range map[string]string{"stale socket": stale, "no socket": stale + "-none"} {
		_, err := Dial(context.Background(), socket, "studio:7445")
		if !errors.Is(err, ErrUnavailable) || errors.Is(err, syscall.ECONNREFUSED) {
			t.Errorf("%s: %v, want only ErrUnavailable", name, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Dial(ctx, stale, "studio:7445"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v, want the cancellation kept", err)
	}
}
