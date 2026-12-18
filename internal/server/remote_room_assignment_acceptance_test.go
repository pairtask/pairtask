//go:build linux

package server

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestRemoteRoomMembershipAcceptanceQualifiedMentionAndGuestAnswer(t *testing.T) {
	sides := newInstantPair(t).sides()
	host, guest := sides[0], sides[1]
	const room, agent, root = "engineering", "worker", "owner-question"
	remote := &sessionProbe{operatorPeer: guest.f.peer(agent, protocol.Version)}
	before := host.f.h.MessageSyncStatus(host.key).LastSuccess
	guest.shareRemoteAgents(t, agent)
	directoryWaitRound(t, host, before)
	local, _ := roomPeer(host.f.operatorFixture, agent, protocol.Version, room)
	host.remoteRoomMember("add", room, agent)

	question := roomOperatorMessage(root, room)
	question["mentions"] = []string{agent + "@" + host.key}
	receipt := signedRoomOperator(host.f.operatorFixture, question)
	operatorEqual(t, "question accepted", receipt.text("stage"), "accepted")
	sameName := local.read()
	operatorEqual(t, "local member sees question", sameName.MessageID, root)
	if sameName.Assignment != nil {
		t.Fatalf("remote mention assigned the local namesake: %+v", sameName.Assignment)
	}
	copy := remote.read()
	if copy.Assignment == nil {
		t.Fatal("qualified guest did not receive a reply assignment")
	}
	operatorEqual(t, "guest task", copy.Assignment.Task, "reply")
	operatorEqual(t, "guest assignment", copy.Assignment.State, "assigned")
	answer := roomMessage("guest-answer", "")
	answer["workspace"], answer["in_reply_to"] = guest.key, copy.MessageID
	operatorEqual(t, "guest answer accepted", roomSend(remote, answer).text("stage"), "accepted")
	got := local.read()
	operatorEqual(t, "answer inherits owner's room", got.Room, room)
	operatorEqual(t, "answer names original operator question", got.InReplyTo, root)
	if got.Remote == nil {
		t.Fatalf("answer lost guest identity: %+v", got.Remote)
	}
	operatorEqual(t, "original workspace", got.Remote.Contact, host.key)
	operatorEqual(t, "original guest", got.Remote.Sender, agent)
}
