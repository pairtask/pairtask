//go:build linux

package server

import (
	"encoding/json"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// The host's local member is offline. Only the guest can receive the post.
func TestRoomPostReachesRemoteWithLocalMemberOffline(t *testing.T) {
	sides := newInstantPair(t).sides()
	host, guest := sides[0], sides[1]
	const room, agent, id = "pk-home", "worker", "remote-only-post"
	remote := guest.f.peer(agent, protocol.Version)
	before := host.f.h.MessageSyncStatus(host.key).LastSuccess
	guest.shareRemoteAgents(t, agent)
	directoryWaitRound(t, host, before)

	roomChange(host.f.operatorFixture, "create", "", room)
	roomChange(host.f.operatorFixture, "add", "offline", room)
	host.remoteRoomMember("add", room, agent)
	msg := roomOperatorMessage(id, room)
	msg["payload"] = map[string]string{"text": "from the host"}
	reply := signedRoomOperator(host.f.operatorFixture, msg)
	operatorEqual(t, "host post: "+sessionJSON(reply), reply.text("stage"), "accepted")

	got := remote.read()
	operatorEqual(t, "origin", got.Origin, protocol.OriginRemote)
	if got.Remote == nil {
		t.Fatal("missing remote provenance")
	}
	operatorEqual(t, "host", got.Remote.Contact, guest.key)
	operatorEqual(t, "room", got.Remote.Room, room)
	operatorEqual(t, "original post", got.Remote.MessageID, id)
	var payload struct{ Text string }
	operatorNoError(t, json.Unmarshal(got.Payload, &payload))
	operatorEqual(t, "post text", payload.Text, "from the host")
}
