//go:build linux

package server

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestRoomGuestClaimsDoneWhilePendingDoesNotTakeThePartLater(t *testing.T) {
	f := openGuestClaimRoom(t, 1)
	f.post(t)
	v := f.guests[0]
	v.link.setOffline(true)
	task := protocol.TaskReply
	operatorEqual(t, "host owns the part", f.change(protocol.TypeClaimSet, task, "Answer").text("type"), protocol.TypeClaimResult)
	operatorEqual(t, "offline guest can claim locally", v.claim(protocol.TypeClaimSet, task).text("type"), protocol.TypeClaimResult)
	operatorEqual(t, "offline guest can finish its work", v.claim(protocol.TypeClaimDone, task).text("type"), protocol.TypeClaimResult)
	v.link.setOffline(false)
	waitGuestClaimView(t, func() sessionWire {
		v.guest.f.h.SyncMessages(v.guest.key)
		return f.change(protocol.TypeClaimGet, task, "")
	}, func(view sessionWire) bool {
		claim, found := guestClaimFor(t, view, guestClaimAgent, task)
		return found && claim.State == protocol.ClaimDone
	})
	operatorEqual(t, "the host frees the slot", f.change(protocol.TypeClaimRelease, task, "").text("type"), protocol.TypeClaimResult)
	got := f.change(protocol.TypeClaimSet, task, "Answer")
	operatorEqual(t, "the guest finished without being promoted to owner: "+sessionJSON(got), got.text("type"), protocol.TypeClaimResult)
}
