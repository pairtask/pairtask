//go:build linux

package server

import (
	"encoding/json"
	"testing"

	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

// operatorPages reads the side's operator history and inbox as the chat
// asks for them.
func (side instantSide) operatorPages() (protocol.HistoryPage, protocol.OperatorPage) {
	t := side.f.t
	t.Helper()
	history := historyCall(side.f.operatorFixture, map[string]any{"type": "operator_history", "page_request": map[string]any{}})
	operatorEqual(t, "history: "+sessionJSON(history), history.text("type"), "operator_history")
	inbox := roomOperator(side.f.operatorFixture, map[string]any{"type": "operator_receive", "page_request": map[string]any{}})
	operatorEqual(t, "inbox: "+sessionJSON(inbox), inbox.text("type"), protocol.TypeOperatorPage)
	return sessionDecode[protocol.HistoryPage](t, history, "history"), sessionDecode[protocol.OperatorPage](t, inbox, "page")
}

// checkChatTakes holds what the broker gave its operator against the
// checks the chat runs on every page, and returns the post named.
func checkChatTakes(t *testing.T, side instantSide, text string) protocol.Message {
	t.Helper()
	history, inbox := side.operatorPages()
	if err := chat.CheckHistory(protocol.PageRequest{}, &history); err != nil {
		t.Fatalf("the chat refuses the host's history: %v", err)
	}
	if err := chat.CheckInbox(protocol.PageRequest{}, &inbox); err != nil {
		t.Fatalf("the chat refuses the host's inbox: %v", err)
	}
	for _, e := range history.Entries {
		if payloadText(t, e.Message) == text {
			return e.Message
		}
	}
	t.Fatalf("no %q in the host's history: %+v", text, history.Entries)
	return protocol.Message{}
}

// cameFrom is the machine and sender a message says it came from, "" for
// a message that names none.
func cameFrom(msg protocol.Message) string {
	if msg.Remote == nil {
		return ""
	}
	return msg.Remote.Contact + " " + msg.Remote.Sender
}

func payloadText(t *testing.T, msg protocol.Message) string {
	t.Helper()
	var payload struct{ Text string }
	if len(msg.Payload) == 0 {
		return ""
	}
	operatorNoError(t, json.Unmarshal(msg.Payload, &payload))
	return payload.Text
}

// A post by another machine's agent in a room here lands in the host
// operator's history and inbox in a shape the chat takes, and names the
// machine it came from: a page the chat refused took All and every room
// with it.
func TestGuestAgentPostKeepsTheHostsChatReadable(t *testing.T) {
	sides := newInstantPair(t).sides()
	host, guest := sides[0], sides[1]
	const room = "engineering"
	first := &sessionProbe{operatorPeer: guest.f.peer("first", protocol.Version)}
	before := host.f.h.MessageSyncStatus(host.key).LastSuccess
	guest.shareRemoteAgents(t, "first")
	directoryWaitRound(t, host, before)
	local, _ := roomPeer(host.f.operatorFixture, "local", protocol.Version, room)
	host.remoteRoomMember("add", room, "first")
	first.send(map[string]any{
		"type": "msg", "message_id": "guest-post", "workspace": guest.key,
		"room": room, "durable": true, "ack_requested": true,
		"payload": map[string]string{"text": "guest progress"},
	})
	operatorEqual(t, "guest post accepted", first.frame().text("stage"), "accepted")
	local.read()
	post := checkChatTakes(t, host, "guest progress")
	operatorEqual(t, "to the room", post.To+" #"+post.Room, "* #"+room)
	operatorEqual(t, "origin", post.Origin, protocol.OriginRemote)
	operatorEqual(t, "history says which machine and agent posted", cameFrom(post), host.key+" first")
}

// The same for another machine's person.
func TestGuestPersonPostKeepsTheHostsChatReadable(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	host, guest := sides[0], sides[1]
	local, _ := roomPeer(host.f.operatorFixture, "local", protocol.Version, room)
	host.personRoomChange("add_person", room)
	got := roomOperator(host.f.operatorFixture, roomOperatorMessage("host-post", room))
	operatorEqual(t, "host post", got.text("stage"), "accepted")
	nextMessage(local)
	copy := guest.awaitPersonRoomCopy(room, "host-post")
	var epoch int64
	operatorNoError(t, guest.f.db.QueryRow("SELECT pairing_epoch FROM peer_contacts WHERE identity_key=?", guest.key).Scan(&epoch))
	reply := guest.f.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: "room_post", ContactKey: guest.key,
		ContactEpoch: epoch, Room: room, ContactText: "reply from person", InReplyTo: copy.MessageID,
		MessageID: "9ca7a434-3b59-425e-ae31-601c2db31cee"})
	operatorEqual(t, "person post result", reply.Type, protocol.TypeOperatorContactResult)
	nextMessage(local)
	post := checkChatTakes(t, host, "reply from person")
	operatorEqual(t, "a person posts as its machine's operator", post.From, protocol.OperatorID)
	operatorEqual(t, "history says which machine's person posted", cameFrom(post), host.key+" ")
}
