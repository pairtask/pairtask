package view

import (
	"cmp"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// relayWords say that a relay had no room for the connection (#793): the
// short line of the machine's status, and the detail of its card, where %s
// is the machine. The card's title is the short line unless it has its own.
// Nothing is broken and nobody has to act, so no card of these offers a
// button.
type relayWords struct{ short, detail, title string }

// cardTitle is the title of the card about machine.
func (w relayWords) cardTitle(machine string) string {
	return strings.ReplaceAll(cmp.Or(w.title, w.short), "%s", machine)
}

var refusedByRelay = map[string]relayWords{
	protocol.RelayFull: {short: "The relay is full",
		detail: "It has no free place right now, so this Mac can't reach %s. Messages wait and go out once a place is free."},
	protocol.RelaySpaceFull: {short: "Your space is at its connection limit",
		detail: "All of its places on the relay are in use. Messages wait and go out once one is free."},
	protocol.RelayWorkspaceFull: {short: "This Mac is at its connection limit",
		detail: "It has as many connections open as it can. Messages to %s go out once one closes."},
	protocol.RelayTooManyAttempts: {short: "Trying again soon",
		detail: "There were too many connection attempts in a short time. This Mac tries again by itself. Your messages wait here and go out then."},
	protocol.RelayMachineBusy: {short: "Too many connections at once", title: "%s is getting too many connections at once",
		detail: "It can't take another one at the moment. Your messages wait here and go out by themselves."},
	protocol.RelayNoReason: {short: "Can't connect through the relay right now",
		detail: "Messages wait and go out by themselves."},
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
