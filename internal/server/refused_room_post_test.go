//go:build linux

package server

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// #748: an agent that is no longer a member of a room on a paired machine
// posts there through the send tool. The host refuses the post, and the
// agent hears of it by itself, without asking request_status.
func TestRefusedRoomPostReachesItsSenderAsANotice(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	worker := mcpAgent(t, sides[1].f.agent, "worker")
	host, guest, local := remoteRoomPairFrom(t, sides, room, "worker")
	mcpTool(t, worker, "send", map[string]any{"workspace": guest.key, "room": room, "text": "while a member", "message_id": "member-post"})
	nextMessage(local)

	host.remoteRoomMember("remove", room, "worker")
	mcpTool(t, worker, "send", map[string]any{"workspace": guest.key, "room": room, "text": "after leaving", "message_id": "lost-post"})
	notice := mcpMessage(t, worker)
	operatorEqual(t, "answers the post", notice.InReplyTo, "lost-post")
	operatorEqual(t, "origin", notice.Origin, protocol.OriginRemote)
	for _, want := range []string{"#" + room, "did not arrive", "not_member", "/rooms " + room + " add @worker@"} {
		if text := string(notice.Payload); !strings.Contains(text, want) {
			t.Errorf("notice lacks %q: %s", want, text)
		}
	}

	status := mcpTool(t, worker, "request_status", map[string]any{"message_id": "lost-post"})
	request, _ := status["request"].(map[string]any)
	operatorEqual(t, "delivery", request["delivery"], any("refused"))
	if reply := request["reply_id"]; reply != nil {
		t.Errorf("the notice counts as the workspace's reply: %v", reply)
	}
}
