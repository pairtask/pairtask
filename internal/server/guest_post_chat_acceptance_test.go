//go:build linux

package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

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

// chatReads holds what the broker gives the side's operator against the
// checks the chat runs on every page, and returns its history.
func chatReads(t *testing.T, side instantSide) []protocol.HistoryEntry {
	t.Helper()
	history, inbox := side.operatorPages()
	if err := chat.CheckHistory(protocol.PageRequest{}, &history); err != nil {
		t.Fatalf("the chat refuses this operator's history: %v", err)
	}
	if err := chat.CheckInbox(protocol.PageRequest{}, &inbox); err != nil {
		t.Fatalf("the chat refuses this operator's inbox: %v", err)
	}
	return history.Entries
}

// checkChatTakes is chatReads, returning the post with that text.
func checkChatTakes(t *testing.T, side instantSide, text string) protocol.Message {
	t.Helper()
	entries := chatReads(t, side)
	for _, e := range entries {
		if payloadText(t, e.Message) == text {
			return e.Message
		}
	}
	t.Fatalf("no %q in the history: %+v", text, entries)
	return protocol.Message{}
}

// historyGroup is chatReads, returning who the message with that ID went
// to here, as its history entry says.
func historyGroup(t *testing.T, side instantSide, id string) string {
	t.Helper()
	entries := chatReads(t, side)
	for _, e := range entries {
		if e.Message.MessageID == id {
			return strings.Join(e.Message.Group, ",")
		}
	}
	t.Fatalf("no %s in the history: %+v", id, entries)
	return ""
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
	got := signedRoomOperator(host.f.operatorFixture, roomOperatorMessage("host-post", room))
	operatorEqual(t, "host post", got.text("stage"), "accepted")
	nextMessage(local)
	copy := guest.awaitPersonRoomCopy(room, "host-post")
	var epoch int64
	operatorNoError(t, guest.f.db.QueryRow("SELECT pairing_epoch FROM peer_contacts WHERE identity_key=?", guest.key).Scan(&epoch))
	reply := guest.f.signedSend(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: "room_post", ContactKey: guest.key,
		ContactEpoch: epoch, Room: room, ContactText: "reply from person", InReplyTo: copy.MessageID,
		ContactParent: copy.Remote.MessageID, MessageID: "9ca7a434-3b59-425e-ae31-601c2db31cee"})
	operatorEqual(t, "person post result", reply.Type, protocol.TypeOperatorContactResult)
	nextMessage(local)
	post := checkChatTakes(t, host, "reply from person")
	operatorEqual(t, "a person posts as its machine's operator", post.From, protocol.OperatorID)
	operatorEqual(t, "history says which machine's person posted", cameFrom(post), host.key+" ")
}

// On the receiving machine, the copy of a room post for its person and an
// agent together is one message to both: the chat must take it, and still
// take it once the copy's import was collected and only the operator's
// own receipt says who got it.
func TestRoomCopyForPersonAndAgentKeepsTheGuestsChatReadable(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	roomPeer(sides[1].f.operatorFixture, "worker", protocol.Version)
	host, guest, local := remoteRoomPairFrom(t, sides, room, "worker")
	host.personRoomChange("add_person", room)
	got := signedRoomOperator(host.f.operatorFixture, roomOperatorMessage("for-both", room))
	operatorEqual(t, "host post", got.text("stage"), "accepted")
	nextMessage(local)
	copy := guest.awaitPersonRoomCopy(room, "for-both")
	operatorEqual(t, "one message to the person and the agent", historyGroup(t, guest, copy.MessageID), "worker,operator")

	_, err := guest.f.db.Exec("UPDATE durable_inbox SET acknowledged_at=CURRENT_TIMESTAMP WHERE message_id=?", copy.MessageID)
	operatorNoError(t, err)
	guest.f.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpRead,
		ContactKey: guest.key, MessageID: "read-copy", ContactRead: []string{"for-both"}})
	operatorNoError(t, guest.f.st.PeerMessages().Collect(context.Background(), time.Now().Add(45*24*time.Hour)))
	operatorEqual(t, "collected: the operator still got it", historyGroup(t, guest, copy.MessageID), "operator")
}
