//go:build linux

package server

import (
	"context"
	"net"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
)

// #786: an address with a typo says what is wrong with it, and nothing the
// network said gets out.
func TestARedemptionSaysWhyItsAddressWasNotReached(t *testing.T) {
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	operatorNoError(t, err)
	nobody := closed.Addr().String()
	closed.Close()
	for name, tc := range map[string]struct {
		dial func(context.Context, string) (net.Conn, error)
		want string
	}{
		"mistyped name": {func(context.Context, string) (net.Conn, error) {
			return nil, &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "private-name", IsNotFound: true}}
		}, protocol.CauseAddressNotFound},
		"wrong port": {func(ctx context.Context, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", nobody)
		}, protocol.CauseConnectionRefused},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := redeemConfig()
			cfg.Dial = tc.dial
			f := newRedeemOperator(t, cfg, filepath.Join(t.TempDir(), "typo.db"))
			redeemReply(t, redeemCommand(f, "typo", "host:443", "739-281"))
			row := awaitRedeemState(t, f, "typo", peer.JoinFailed)
			operatorEqual(t, "cause", row.RedeemError, tc.want)
			status := sessionJSON(pairingCommand(f.operatorFixture, "status", "typo"))
			operatorEqual(t, "network text stays out", strings.Contains(status, "private-name") || strings.Contains(status, nobody), false)
		})
	}
}
