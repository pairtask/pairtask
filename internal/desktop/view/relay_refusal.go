package view

import "github.com/pairtask/pairtask/internal/protocol"

// relayWords say that a relay had no room for the connection (#793): the
// short line of the machine's status, and the detail of its card, where %s
// is the machine. Nothing is broken and nobody has to act, so no card of
// these offers a button.
type relayWords struct{ short, detail string }

var refusedByRelay = map[string]relayWords{
	protocol.RelayFull: {"The relay is full",
		"It has no free place right now, so this Mac can't reach %s. Messages wait and go out once a place is free."},
	protocol.RelaySpaceFull: {"Your space is at its connection limit",
		"All of its places on the relay are in use. Messages wait and go out once one is free."},
	protocol.RelayWorkspaceFull: {"This Mac is at its connection limit",
		"It has as many connections open as it can. Messages to %s go out once one closes."},
	protocol.RelayTooManyAttempts: {"Trying again soon",
		"This Mac tried to connect too often in a short time. It goes on by itself."},
	protocol.RelayMachineBusy: {"Busy with other connections",
		"%s has no free place for another connection right now. Messages wait and go out by themselves."},
	protocol.RelayNoReason: {"Can't connect through the relay right now",
		"Messages wait and go out by themselves."},
}

// relayRefused is what to say when the relay's refusal is why c can't be
// reached now. A reason this version doesn't know reads like none.
func relayRefused(c protocol.PairingContactView) (relayWords, bool) {
	if c.Summary == nil || c.Summary.Sync.RelayRefusal == "" {
		return relayWords{}, false
	}
	if words, ok := refusedByRelay[c.Summary.Sync.RelayRefusal]; ok {
		return words, true
	}
	return refusedByRelay[protocol.RelayNoReason], true
}
