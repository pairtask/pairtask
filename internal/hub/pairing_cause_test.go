package hub

import (
	"context"
	"errors"
	"testing"

	"github.com/pairtask/pairtask/internal/peer"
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
	} {
		if got := PairingCause(tc.err); got != tc.want {
			t.Fatalf("PairingCause = %q, want %q", got, tc.want)
		}
	}
}
