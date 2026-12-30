package chat

import (
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestAFailedPairingRowSaysWhatToCheck(t *testing.T) {
	m := &Model{}
	row := func(cause string) string {
		return m.joinRow(protocol.PairingJoinView{OperationID: "op", Destination: "stduio.local:7445", State: "failed", RedeemError: cause,
			CreatedAt: time.Now(), UpdatedAt: time.Now()})
	}
	if got := row(protocol.CauseAddressNotFound); !strings.Contains(got, "check the address for a typo") || strings.Contains(got, protocol.CauseAddressNotFound) {
		t.Errorf("mistyped name shows %q", got)
	}
	if got := row("invitation_expired"); !strings.Contains(got, "invitation_expired") {
		t.Errorf("another cause was lost: %q", got)
	}
}
