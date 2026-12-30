package hub

import (
	"errors"
	"net"
	"syscall"

	"github.com/pairtask/pairtask/internal/peer/egress"
	"github.com/pairtask/pairtask/internal/protocol"
)

// dialError is a redemption that never reached the address it was given
// (#786). PairingCause tells these apart, so a typo doesn't read as "other".
type dialError struct{ error }

func (e dialError) Unwrap() error { return e.error }

// dialCauses are the fixed causes of a connection that couldn't be made,
// first match wins. In a sandbox the connector dials and answers only
// "refused", for a name it can't find or an address it may not use, or
// "failed".
var dialCauses = []struct {
	cause string
	match func(error) bool
}{
	{protocol.CauseTimeout, func(err error) bool { var n net.Error; return errors.As(err, &n) && n.Timeout() }},
	{protocol.CauseAddressNotFound, func(err error) bool { var d *net.DNSError; return errors.As(err, &d) && d.IsNotFound }},
	{protocol.CauseAddressRefused, isAny(egress.ErrRefused)},
	{protocol.CauseConnector, isAny(egress.ErrUnavailable, egress.ErrProtocol)},
	{protocol.CauseConnectionRefused, isAny(syscall.ECONNREFUSED)},
	{protocol.CauseNoRoute, isAny(syscall.ENETUNREACH, syscall.ENETDOWN)}, // not EHOSTUNREACH: that is a machine that is off
}

func isAny(targets ...error) func(error) bool {
	return func(err error) bool {
		for _, t := range targets {
			if errors.Is(err, t) {
				return true
			}
		}
		return false
	}
}

func dialCause(err error) string {
	for _, c := range dialCauses {
		if c.match(err) {
			return c.cause
		}
	}
	return protocol.CauseConnectFailed
}
