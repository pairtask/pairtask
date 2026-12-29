//go:build linux

package server

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

const replyRoutingRoom = "engineering"

func TestHostRoomReplyToGuestReachesRoomAndKeepsParent(t *testing.T) {
	sides := newInstantPair(t).sides()
	guestAuthor := &sessionProbe{operatorPeer: sides[1].f.peer("worker", protocol.Version)}
	host, guest, local := remoteRoomPairFrom(t, sides, replyRoutingRoom, "worker")
	observer, _ := roomPeer(host.f.operatorFixture, "observer", protocol.Version, replyRoutingRoom)
	host.shareRemoteAgents(t, "local")
	const guestID = "guest-original-post"
	post := roomMessage(guestID, "")
	post["workspace"], post["room"] = guest.key, replyRoutingRoom
	operatorEqual(t, "guest post accepted", roomSend(guestAuthor, post).text("stage"), "accepted")
	parent := nextMessage(local)
	operatorEqual(t, "guest post enters the host room", parent.Room, replyRoutingRoom)
	operatorEqual(t, "observer gets the same parent", nextMessage(observer).MessageID, parent.MessageID)

	const replyID = "answer-in-host-room"
	reply := roomMessage(replyID, protocol.Broadcast)
	reply["in_reply_to"] = parent.MessageID // inherit the room from the import
	roomRecipients(t, roomSend(local, reply), "observer", protocol.OperatorID)
	verifyHostRoomReply(t, nextMessage(observer), replyID, parent.MessageID)

	onGuest := nextMessage(guestAuthor)
	if onGuest.Remote == nil {
		t.Fatal("guest received a message without its room origin")
	}
	operatorEqual(t, "guest gets a copy of the host room", onGuest.Remote.Room, replyRoutingRoom)
	operatorEqual(t, "copy is sent from the host", onGuest.Remote.Contact, guest.key)
	operatorEqual(t, "copy is the accepted host answer", onGuest.Remote.MessageID, replyID)
	operatorEqual(t, "guest sees the answer under its own original post", onGuest.InReplyTo, guestID)

	again := roomSend(local, reply)
	operatorEqual(t, "retry returns the retained acknowledgment", sessionDecode[bool](t, again, "repeated"), true)
	roomRecipients(t, again, "observer", protocol.OperatorID)
	roomRecipients(t, roomSend(local, roomScope("after-retry", replyRoutingRoom)), "observer", protocol.OperatorID)
	operatorEqual(t, "observer sees no second reply", nextMessage(observer).MessageID, "after-retry")
	assertOneRoomReplyInOperatorInbox(t, host.f.operatorFixture, replyID, parent.MessageID)
}

func verifyHostRoomReply(t *testing.T, got protocol.Message, reply, parent string) {
	t.Helper()
	operatorEqual(t, "reply identity", got.MessageID, reply)
	operatorEqual(t, "reply stays in the room", got.Room, replyRoutingRoom)
	operatorEqual(t, "reply retains the imported parent", got.InReplyTo, parent)
}

func assertOneRoomReplyInOperatorInbox(t *testing.T, f *operatorFixture, reply, parent string) {
	t.Helper()
	seen := 0
	for _, msg := range inboxReadPage(f, 0, 0, 32).Messages {
		if msg.MessageID == reply {
			seen++
			verifyHostRoomReply(t, msg, reply, parent)
		}
	}
	operatorEqual(t, "operator gets exactly one copy", seen, 1)
}

func TestGuestRoomReplyRespectsMembershipAndParentReceipt(t *testing.T) {
	sides := newInstantPair(t).sides()
	guestAuthor := &sessionProbe{operatorPeer: sides[1].f.peer("worker", protocol.Version)}
	host, guest, local := remoteRoomPairFrom(t, sides, replyRoutingRoom, "worker")
	outsider, _ := roomPeer(host.f.operatorFixture, "outsider", protocol.Version)
	namesake, _ := roomPeer(host.f.operatorFixture, "worker", protocol.Version)
	post := roomMessage("guest-parent-before-namesake", "")
	post["workspace"], post["room"] = guest.key, replyRoutingRoom
	operatorEqual(t, "guest post accepted", roomSend(guestAuthor, post).text("stage"), "accepted")
	parent := nextMessage(local)

	checkRefusedGuestRoomReply(t, outsider, "outside-room-reply", parent.MessageID)
	roomChange(host.f.operatorFixture, "add", "worker", replyRoutingRoom)
	checkRefusedGuestRoomReply(t, namesake, "unseen-parent-reply", parent.MessageID)

	for _, msg := range inboxReadPage(host.f.operatorFixture, 0, 0, 32).Messages {
		if msg.MessageID == "outside-room-reply" || msg.MessageID == "unseen-parent-reply" {
			t.Fatalf("refused reply reached the operator: %+v", msg)
		}
	}
}

func checkRefusedGuestRoomReply(t *testing.T, author *sessionProbe, id, parent string) {
	t.Helper()
	reply := roomMessage(id, protocol.Broadcast)
	reply["in_reply_to"] = parent
	operatorEqual(t, "reply is refused before delivery", roomSend(author, reply).text("type"), protocol.TypeError)
}

func TestReplyToRoomHostedElsewhereKeepsGoingBackToHost(t *testing.T) {
	sides := newInstantPair(t).sides()
	guestAuthor := &sessionProbe{operatorPeer: sides[1].f.peer("worker", protocol.Version)}
	host, _, local := remoteRoomPairFrom(t, sides, replyRoutingRoom, "worker")
	const rootID = "question-from-host"
	root := roomOperatorMessage(rootID, replyRoutingRoom)
	operatorEqual(t, "host post accepted", signedRoomOperator(host.f.operatorFixture, root).text("stage"), "accepted")
	nextMessage(local)
	imported := nextMessage(guestAuthor)
	if imported.Remote == nil {
		t.Fatal("guest did not receive a room copy")
	}
	operatorEqual(t, "copy names the original room", imported.Remote.Room, replyRoutingRoom)

	reply := roomMessage("guest-reply-routed-back", protocol.OperatorID)
	reply["in_reply_to"] = imported.MessageID // no explicit workspace is needed
	outcome := roomSend(guestAuthor, reply)
	operatorEqual(t, "answer to hosted copy is accepted: "+sessionJSON(outcome), outcome.text("stage"), "accepted")
	atHost := nextMessage(local)
	operatorEqual(t, "answer goes to the host room", atHost.Room, replyRoutingRoom)
	operatorEqual(t, "the host sees its own parent ID", atHost.InReplyTo, rootID)
}
