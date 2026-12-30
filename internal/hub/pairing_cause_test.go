package hub

import (
	"context"
	"errors"
	"net"
	"os"
	"syscall"
	"testing"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/peer/egress"
)

func TestPairingCauseFixedRefusalAndWrappedTimeout(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&peer.JoinRefusal{Reason: "invitation_consumed"}, "invitation_consumed"},
		{&peer.JoinRefusal{Reason: "invite_used_up"}, "invite_used_up"},
		{&peer.JoinRefusal{Reason: "arbitrary remote text"}, "refused"},
		{errors.Join(peer.ErrExchangeFailed, context.DeadlineExceeded), "timeout"},
		{errors.New("private provider detail"), "other"},
		{dialError{context.DeadlineExceeded}, "timeout"},
		{dialError{&net.DNSError{Err: "i/o timeout", IsTimeout: true}}, "timeout"},
		{dialError{&net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "stduio", IsNotFound: true}}}, "address_not_found"},
		{dialError{egress.ErrRefused}, "address_refused"},
		{dialError{&net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}}, "connection_refused"},
		{dialError{&net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ENETUNREACH)}}, "no_route"},
		{dialError{&net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.EHOSTUNREACH)}}, "connect_failed"},
		{dialError{egress.ErrDialFailed}, "connect_failed"},
		{dialError{egress.ErrUnavailable}, "connector_unavailable"},
		{dialError{errors.Join(egress.ErrProtocol, syscall.ECONNRESET)}, "connector_unavailable"},
		{dialError{errors.Join(egress.ErrUnavailable, context.DeadlineExceeded)}, "timeout"},
		{dialError{errors.New("private provider detail")}, "connect_failed"},
		{syscall.ECONNREFUSED, "other"}, // not from a redemption's own call
	} {
		if got := PairingCause(tc.err); got != tc.want {
			t.Fatalf("PairingCause = %q, want %q", got, tc.want)
		}
	}
}
