//go:build linux

package server

import (
	"github.com/pairtask/pairtask/internal/protocol"
	"testing"
)

// Use the continuously enrolled worker as a delivery barrier. A retry
// must not give a new member a message from outside their membership.
func TestRemoteRoomPersonRetryPreservesMembershipGaps(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	worker := mcpAgent(t, sides[1].f.agent, "worker")
	host, guest, local := remoteRoomPairFrom(t, sides, room, "worker")
	send := func(id string) sessionWire {
		t.Helper()
		result := signedRoomOperator(host.f.operatorFixture, roomOperatorMessage(id, room))
		operatorEqual(t, id, result.text("stage"), "accepted")
		return result
	}
	post := func(id string) protocol.Message {
		t.Helper()
		send(id)
		operatorEqual(t, "local message", nextMessage(local).MessageID, id)
		m := mcpMessage(t, worker)
		operatorEqual(t, "guest message", m.Remote.MessageID, id)
		return m
	}
	first := post("before")
	host.personRoomChange("add_person", room)
	operatorEqual(t, "pre-join retry", sessionDecode[bool](t, send("before"), "repeated"), true)
	shared := post("together")
	checkPersonCopy(t, guest, first.MessageID, 0)
	checkPersonCopy(t, guest, shared.MessageID, 1)
	host.personRoomChange("remove_person", room)
	gap := post("removed")
	checkPersonCopy(t, guest, gap.MessageID, 0)
	host.personRoomChange("add_person", room)
	operatorEqual(t, "retry during gap", sessionDecode[bool](t, send("removed"), "repeated"), true)
	operatorEqual(t, "retry first membership", sessionDecode[bool](t, send("together"), "repeated"), true)
	last := post("rejoined")
	checkPersonCopy(t, guest, shared.MessageID, 1)
	checkPersonCopy(t, guest, gap.MessageID, 0)
	checkPersonCopy(t, guest, last.MessageID, 1)
}
