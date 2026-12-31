package hub

import (
	"errors"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
)

// relayRefusal is why a relay, or the machine behind it, had no room for a
// connection (#793), or "" when something else failed. The other machine may
// be fine then.
func relayRefusal(err error) string {
	if reason, ok := space.RelayRefusedFor(err); ok {
		return reason
	}
	if errors.Is(err, space.ErrRelayDeclined) {
		return protocol.RelayMachineBusy // it declines only for want of room
	}
	if errors.Is(err, space.ErrRelayFull) {
		return protocol.RelayNoReason
	}
	return ""
}

// triesSoon: err says that this call had no chance now, not that the machine
// can't be reached, so another one follows in seconds.
func triesSoon(err error) bool {
	return clearsSoon(relayRefusal(err)) || errors.Is(err, errGaveWay)
}

// failedWith is the outcome of a session that ended with err.
func failedWith(token dialToken, err error) syncOutcome {
	return syncOutcome{token: token, failure: classifySync(err), relay: relayRefusal(err)}
}
