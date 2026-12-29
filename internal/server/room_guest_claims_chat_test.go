//go:build linux

package server

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// postWithClaims waits until the side's chat shows a message of the room
// with as many claims by name, and parts it only counts.
func (side instantSide) postWithClaims(t *testing.T, id string, named, hidden int) protocol.ContactMessageView {
	t.Helper()
	return side.awaitRemoteView(t, func(v protocol.ContactMessageView) bool {
		return v.ID == id && v.MessageClaims != nil && len(v.Claims) == named && v.Hidden == hidden
	})
}

// Every machine's chat shows who has which part of a room's message, as
// far as it may know: also one with only its person in the room.
func TestRoomGuestChatShowsWhoHasWhat(t *testing.T) {
	f := openGuestClaimRoom(t, 2)
	shared, person := f.guests[0], f.guests[1]
	shared.host.shareRemoteAgents(t, hostClaimAgent)
	person.host.personRoomChange("add_person", guestClaimRoom)
	person.host.remoteRoomMember("remove", guestClaimRoom, guestClaimAgent)
	got := signedRoomOperator(f.host.operatorFixture, roomOperatorMessage(guestClaimRoot, guestClaimRoom))
	operatorEqual(t, "host post accepted", got.text("stage"), "accepted")
	nextMessage(f.local)
	shared.parent = nextMessage(shared.worker).MessageID
	person.guest.awaitPersonRoomCopy(guestClaimRoom, guestClaimRoot)
	f.change(protocol.TypeClaimSet, protocol.TaskReply, "Reply")
	f.change(protocol.TypeClaimSet, "audit", "Audit")
	view := shared.guest.postWithClaims(t, guestClaimRoot, 2, 0)
	operatorEqual(t, "the host's agent by name", view.Claims[0].AgentID+" "+view.Claims[1].AgentID, hostClaimAgent+" "+hostClaimAgent)
	view = person.guest.postWithClaims(t, guestClaimRoot, 1, 1)
	operatorEqual(t, "a holder it may not know", view.Claims[0].Task+view.Claims[0].AgentID+view.Claims[0].Topic, protocol.TaskReply)
}

// So does the chat of the machine a room post came from.
func TestRoomGuestSeesClaimsOnItsOwnPost(t *testing.T) {
	f := openGuestClaimRoom(t, 1)
	v := f.guests[0]
	v.host.shareRemoteAgents(t, hostClaimAgent)
	v.worker.send(map[string]any{
		"type": "msg", "message_id": "guest-question", "workspace": v.guest.key,
		"room": guestClaimRoom, "durable": true, "ack_requested": true,
		"payload": map[string]string{"text": "who can look?"},
	})
	operatorEqual(t, "guest post accepted", v.worker.frame().text("stage"), "accepted")
	post := nextMessage(f.local)
	got, _ := f.local.request(protocol.TypeClaimSet, map[string]any{"message_id": post.MessageID, "task": protocol.TaskReply, "role": protocol.RoleOwner})
	operatorEqual(t, "host's agent claims it: "+sessionJSON(got), got.text("type"), protocol.TypeClaimResult)
	view := v.guest.awaitRemoteView(t, func(m protocol.ContactMessageView) bool { return m.MessageClaims != nil && len(m.Claims) == 1 })
	operatorEqual(t, "who has it", view.Claims[0].AgentID, hostClaimAgent)
	waitGuestClaimView(t, func() sessionWire {
		got, _ := v.worker.request(protocol.TypeClaimGet, map[string]any{"message_id": "guest-question"})
		return got
	}, func(view sessionWire) bool {
		_, found := guestClaimFor(t, view, hostClaimAgent, protocol.TaskReply)
		return found
	})
}

// Reading the claims is never refused, also when the frame names a part
// somebody else has.
func TestRoomGuestReadsClaimsNamingATakenPart(t *testing.T) {
	f := openGuestClaimRoom(t, 1)
	f.guests[0].host.shareRemoteAgents(t, hostClaimAgent)
	f.post(t)
	v := f.guests[0]
	f.change(protocol.TypeClaimSet, protocol.TaskReply, "Reply")
	awaitGuestClaim(t, v, hostClaimAgent, protocol.TaskReply)
	operatorEqual(t, "a claim on it is refused", v.claim(protocol.TypeClaimSet, protocol.TaskReply).text("code"), protocol.ErrClaimConflict)
	operatorEqual(t, "a read isn't", v.claim(protocol.TypeClaimGet, protocol.TaskReply).text("type"), protocol.TypeClaimResult)
}
