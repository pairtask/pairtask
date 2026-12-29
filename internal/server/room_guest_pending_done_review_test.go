//go:build linux

package server

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestRoomGuestLocallyFinishedAuditWhileHostOwnerRemainsActive(t *testing.T) {
	f := openGuestClaimRoom(t, 1)
	f.post(t)
	v := f.guests[0]
	v.link.setOffline(true)
	const audit = "audit"
	operatorEqual(t, "host takes the audit", f.change(protocol.TypeClaimSet, audit, "Audit").text("type"), protocol.TypeClaimResult)
	operatorEqual(t, "guest claims while offline", v.claim(protocol.TypeClaimSet, audit).text("type"), protocol.TypeClaimResult)
	operatorEqual(t, "guest can finish its local work", v.claim(protocol.TypeClaimDone, audit).text("type"), protocol.TypeClaimResult)
	view := v.guest.postWithClaims(t, guestClaimRoot, 1, 0)
	operatorEqual(t, "the one guest-visible claim is local", view.Claims[0].AgentID, guestClaimAgent)
	operatorEqual(t, "the guest finished locally", view.Claims[0].State, protocol.ClaimDone)
	operatorEqual(t, "the host has yet to confirm it", view.Claims[0].Pending, true)
	owner, found := guestClaimFor(t, f.change(protocol.TypeClaimGet, audit, ""), hostClaimAgent, audit)
	operatorEqual(t, "host still has its own holder", found, true)
	operatorEqual(t, "host's holder is still working", owner.State, protocol.ClaimActive)
}
