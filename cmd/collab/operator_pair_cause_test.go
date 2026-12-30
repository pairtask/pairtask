package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestAFailedRedeemSaysWhatToCheck(t *testing.T) {
	for cause, want := range map[string]string{
		protocol.CauseAddressNotFound:   "check the address for a typo",
		protocol.CauseConnectionRefused: "turn on pairing on the other machine",
		protocol.CauseTimeout:           "that the other machine is on",
		"invitation_expired":            `redemption cause: "invitation_expired"`, // no advice of its own
	} {
		var out, diagnostic bytes.Buffer
		join := protocol.PairingJoinView{OperationID: "op", State: string(peer.JoinFailed), RedeemError: cause}
		if code := reportRedeem(&out, &diagnostic, false, join); code == 0 {
			t.Errorf("%s: exit 0 for a failed redemption", cause)
		}
		lines := strings.Split(strings.TrimSpace(diagnostic.String()), "\n")
		if last := lines[len(lines)-1]; !strings.Contains(last, want) {
			t.Errorf("%s: last line %q, want %q", cause, last, want)
		}
	}
}
