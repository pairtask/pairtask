//go:build linux

package server

import (
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/protocol"
)

// #748: an agent is taken out of a room on a paired machine. It is told
// so, a post there through the send tool comes back with an advisory, and
// the host's refusal of that post reaches the agent by itself, without
// asking request_status.
func TestAgentTakenOutOfAPairedRoomIsTold(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	worker := mcpAgent(t, sides[1].f.agent, "worker")
	host, guest, local := remoteRoomPairFrom(t, sides, room, "worker")
	post := func(id string) map[string]any {
		return mcpTool(t, worker, "send", map[string]any{"workspace": guest.key, "room": room, "text": "post", "message_id": id})
	}
	listed(t, worker, room)
	operatorEqual(t, "no advisory for a member", post("member-post")["room_advisory"], nil)
	nextMessage(local)

	host.remoteRoomMember("remove", room, "worker")
	removed := mcpMessage(t, worker)
	operatorEqual(t, "answers nothing", removed.InReplyTo, "")
	noticeHas(t, removed, "no longer in #"+room, "/rooms "+room+" add @worker@")

	advice, _ := post("lost-post")["room_advisory"].(string)
	if !strings.Contains(advice, "doesn't list you") {
		t.Errorf("send says nothing of the room: %q", advice)
	}
	refused := mcpMessage(t, worker)
	operatorEqual(t, "answers the post", refused.InReplyTo, "lost-post")
	noticeHas(t, refused, "#"+room, "did not arrive", "not_member", "/rooms "+room+" add @worker@")

	status := mcpTool(t, worker, "request_status", map[string]any{"message_id": "lost-post"})
	request, _ := status["request"].(map[string]any)
	operatorEqual(t, "delivery", request["delivery"], any("refused"))
	if reply := request["reply_id"]; reply != nil {
		t.Errorf("the notice counts as the workspace's reply: %v", reply)
	}
}

// An answer names no room: the message it answers does. It gets the same
// advisory, and so does its retry.
func TestAnswerToAPairedRoomAfterRemovalIsAdvised(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	worker := mcpAgent(t, sides[1].f.agent, "worker")
	host, guest, local := remoteRoomPairFrom(t, sides, room, "worker")
	listed(t, worker, room)
	operatorEqual(t, "question accepted", signedRoomOperator(host.f.operatorFixture, roomOperatorMessage("question", room)).text("stage"), "accepted")
	nextMessage(local)
	question := mcpMessage(t, worker)
	answer := func(id string) any {
		return mcpTool(t, worker, "send", map[string]any{"workspace": guest.key, "in_reply_to": question.MessageID, "text": "answer", "message_id": id})["room_advisory"]
	}
	operatorEqual(t, "no advisory for a member", answer("in-time"), nil)
	nextMessage(local)

	host.remoteRoomMember("remove", room, "worker")
	noticeHas(t, mcpMessage(t, worker), "no longer in #"+room)
	for _, attempt := range []string{"first", "retry"} {
		if answer("too-late") == nil {
			t.Errorf("%s: an answer to #%s carries no advisory", attempt, room)
		}
	}
	refused := mcpMessage(t, worker)
	operatorEqual(t, "answers the answer", refused.InReplyTo, "too-late")
	noticeHas(t, refused, "not_member")
}

// listed waits until list_rooms shows the agent in the paired room.
func listed(t *testing.T, agent *mcp.ClientSession, room string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		hosted, _ := mcpTool(t, agent, "list_rooms", nil)["hosted_rooms"].([]any)
		for _, r := range hosted {
			if entry, _ := r.(map[string]any); entry["room"] == room {
				return
			}
		}
	}
	t.Fatal("the paired room was never listed")
}

func noticeHas(t *testing.T, notice protocol.Message, wants ...string) {
	t.Helper()
	operatorEqual(t, "origin", notice.Origin, protocol.OriginRemote)
	for _, want := range wants {
		if text := string(notice.Payload); !strings.Contains(text, want) {
			t.Errorf("notice lacks %q: %s", want, text)
		}
	}
}
