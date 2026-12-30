package hub

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Every failure of a session this side opened names the workspace it was
// with, as the answering side's lines do: with several paired, a line that
// only says why it failed doesn't say which one to look at.
func TestAFailedCallNamesTheWorkspaceInTheLog(t *testing.T) {
	h := newTestHub(t)
	var log bytes.Buffer
	h.log = slog.New(slog.NewTextHandler(&log, nil))
	h.SetPairing(PairingConfig{Clock: time.Now, Dial: func(context.Context, string) (net.Conn, error) {
		return nil, context.DeadlineExceeded
	}})
	ctx := context.Background()
	messageSyncEqual(t, h.loadIdentity(ctx), "")
	h.msgs.init()
	keys := []string{"sha256:" + strings.Repeat("a", 64), "sha256:" + strings.Repeat("b", 64)}
	for i, key := range keys {
		messageWorkerContactWithKey(t, h, i, key)
	}
	for _, tc := range []struct {
		line string
		fail func(key string)
	}{
		{"message sync failed", func(key string) { h.syncContact(ctx, key) }},
		{"message link ended", func(key string) { h.afterLink(ctx, &liveLink{contact: key}, context.DeadlineExceeded) }},
		{"control session failed", func(key string) {
			c, _, err := h.store.Contact(ctx, key)
			messageWorkerOK(t, err)
			h.controlDial(ctx, c, []string{"peer:443"}, 0)
		}},
	} {
		for _, key := range keys {
			log.Reset()
			tc.fail(key)
			if got := log.String(); !strings.Contains(got, tc.line) || !strings.Contains(got, "contact="+protocol.ShortKey(key)) {
				t.Errorf("%s: want the line with contact %s, got %q", tc.line, protocol.ShortKey(key), got)
			}
		}
	}
}
