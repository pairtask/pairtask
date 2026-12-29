//go:build linux

package server

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// An agent whose claim came second is told so once, with who has the part,
// and once more when it gets it.
func TestRoomGuestClaimsTellTheAgentItsPlace(t *testing.T) {
	f := openGuestClaimRoom(t, 1)
	f.guests[0].host.shareRemoteAgents(t, hostClaimAgent)
	f.post(t)
	v := f.guests[0]
	v.link.setOffline(true)
	f.change(protocol.TypeClaimSet, protocol.TaskReply, "Reply")
	operatorEqual(t, "an offline guest can claim", v.claim(protocol.TypeClaimSet, protocol.TaskReply).text("type"), protocol.TypeClaimResult)
	v.link.setOffline(false)
	v.guest.f.h.SyncMessages(v.guest.key)
	expect := func(what string, words ...string) {
		t.Helper()
		got := nextMessage(v.worker)
		operatorEqual(t, what+" answers the room's message", got.InReplyTo, v.parent)
		operatorEqual(t, what+" is pairtask's own", got.From, protocol.SystemSenderID)
		for _, w := range words {
			if !strings.Contains(payloadText(t, got), w) {
				t.Fatalf("%s lacks %q: %s", what, w, payloadText(t, got))
			}
		}
	}
	expect("the first notice", "came second", "@"+hostClaimAgent, "task reply", "#"+guestClaimRoom)
	f.change(protocol.TypeClaimSet, "tests", "Tests") // moves nobody: no notice
	f.change(protocol.TypeClaimRelease, protocol.TaskReply, "")
	expect("the second notice", "You have task reply")
}
