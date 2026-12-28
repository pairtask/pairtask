//go:build linux

package server

import (
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestPeerRoomTagReachesTheGuestPerson(t *testing.T) {
	for _, tc := range []struct {
		name       string
		knownOlder bool
		unshared   bool
	}{
		{name: "tag arrives"},
		{name: "older peer still gets post", knownOlder: true},
		{name: "unshared author is reported without a peer copy", unshared: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const room = "engineering"
			sides := newInstantPair(t).sides()
			host, guest := sides[0], sides[1]
			author := mcpAgent(t, host.f.agent, "author")
			roomChange(host.f.operatorFixture, "create", "", room)
			roomChange(host.f.operatorFixture, "add", "author", room)
			if !tc.unshared {
				host.shareRemoteAgents(t, "author")
			}
			host.personRoomChange("add_person", room)
			if tc.knownOlder {
				_, err := host.f.db.Exec("UPDATE peer_contacts SET peer_version=? WHERE identity_key=?", int(messaging.ReviewBindVersion), host.key)
				operatorNoError(t, err)
			}

			const id = "host-tags-guest-person"
			target := "operator@" + host.key
			post := map[string]any{"to": protocol.Broadcast, "room": room, "message_id": id, "text": "Please look", "mentions": []string{target}}
			out := mcpTool(t, author, "send", post)
			operatorEqual(t, "post accepted: "+sessionJSON(out), out["broker_outcome"], any(protocol.StageAccepted))
			if tc.knownOlder || tc.unshared {
				untagged, _ := out["untagged"].([]any)
				operatorEqual(t, "downgrade identifies the missed attention", slices.Contains(untagged, any(target)), true)
				retry := mcpTool(t, author, "send", post)
				operatorEqual(t, "retry repeats the downgrade", sessionJSON(retry["untagged"]), sessionJSON(untagged))
			} else {
				operatorEqual(t, "no downgrade", out["untagged"], any(nil))
			}
			if tc.unshared {
				marker := signedRoomOperator(host.f.operatorFixture, roomOperatorMessage("host-marker", room))
				operatorEqual(t, "host operator post is accepted", marker.text("stage"), protocol.StageAccepted)
				guest.awaitPersonRoomCopy(room, "host-marker")
				for _, copy := range inboxReadPage(guest.f.operatorFixture, 0, 0, 32).Messages {
					if copy.Remote != nil && copy.Remote.MessageID == id {
						t.Fatalf("unshared author reached the guest: %+v", copy)
					}
				}
				return
			}
			copy := guest.awaitPersonRoomCopy(room, id)
			operatorEqual(t, "one durable copy to the admitted person", copy.Durable, true)
			operatorEqual(t, "attention arrives only on a supporting peer", slices.Contains(copy.Mentions, protocol.OperatorID), !tc.knownOlder)
			operatorEqual(t, "a tag never assigns a reply", copy.Assignment == nil, true)
		})
	}
}

func TestPeerRoomTagReachesTheHostPerson(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	worker := &sessionProbe{operatorPeer: sides[1].f.peer("worker", protocol.Version)}
	host, guest, local := remoteRoomPairFrom(t, sides, room, "worker")

	post := roomMessage("guest-tags-host-person", "")
	post["workspace"], post["room"] = guest.key, room
	post["mentions"] = []string{protocol.OperatorID}
	out := roomSend(worker, post)
	operatorEqual(t, "post accepted: "+sessionJSON(out), out.text("stage"), protocol.StageAccepted)
	got := nextMessage(local)
	operatorEqual(t, "post reaches the original room", got.Room, room)
	checkPersonCopy(t, host, got.MessageID, 1)
	for _, copy := range inboxReadPage(host.f.operatorFixture, 0, 0, 32).Messages {
		if copy.MessageID == got.MessageID {
			operatorEqual(t, "operator receives the explicit tag", slices.Contains(copy.Mentions, protocol.OperatorID), true)
			operatorEqual(t, "a tag never assigns a reply", copy.Assignment == nil, true)
			return
		}
	}
	t.Fatalf("host operator did not see room post %s", got.MessageID)
}

func TestPeerRoomTagRefusesAPersonOutsideTheRoom(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	sides[1].f.peer("worker", protocol.Version)
	host, _, author := remoteRoomPairFrom(t, sides, room, "worker")
	host.shareRemoteAgents(t, "local")
	before := host.f.count("messages")
	post := roomScope("agent-member-is-not-person-member", room)
	post["mentions"] = []string{"operator@" + host.key}
	out := roomSend(author, post)
	operatorEqual(t, "an agent's membership does not admit its person", out.text("code"), protocol.ErrInvalidMention)
	operatorEqual(t, "no partial room post is persisted", host.f.count("messages"), before)
}
