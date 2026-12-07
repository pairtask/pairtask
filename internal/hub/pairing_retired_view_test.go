package hub

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
)

func TestPairingRetiredJoinViewKeepsHistoricalState(t *testing.T) {
	at := time.Now()
	view := joinView(peer.JoinRecord{OperationID: "old-join", State: peer.JoinAwaitingAcceptance, RetiredAt: at, RedeemError: "timeout"})
	messageSyncEqual(t, view.State, string(peer.JoinAwaitingAcceptance))
	messageSyncEqual(t, view.RedeemError, "timeout")
	if view.RetiredAt == nil || !view.RetiredAt.Equal(at) {
		t.Fatal("operator view lost durable retirement marker")
	}
}
