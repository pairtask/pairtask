//go:build linux

package server

import (
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

const (
	guestTagRoom      = "engineering"
	guestTagMessageID = "host-tags-guest-person"
)

type guestPersonTagFixture struct {
	host, guest instantSide
	author      *mcp.ClientSession
}

func newGuestPersonTagFixture(t *testing.T, shareAuthor bool) guestPersonTagFixture {
	t.Helper()
	sides := newInstantPair(t).sides()
	host, guest := sides[0], sides[1]
	author := mcpAgent(t, host.f.agent, "author")
	roomChange(host.f.operatorFixture, "create", "", guestTagRoom)
	roomChange(host.f.operatorFixture, "add", "author", guestTagRoom)
	if shareAuthor {
		host.shareRemoteAgents(t, "author")
	}
	host.personRoomChange("add_person", guestTagRoom)
	return guestPersonTagFixture{host: host, guest: guest, author: author}
}

func (f guestPersonTagFixture) taggedPost() map[string]any {
	return map[string]any{
		"to": protocol.Broadcast, "room": guestTagRoom, "message_id": guestTagMessageID,
		"text": "Please look", "mentions": []string{"operator@" + f.host.key},
	}
}

func (f guestPersonTagFixture) checkGuestCopy(t *testing.T, tagged bool) {
	t.Helper()
	copy := f.guest.awaitPersonRoomCopy(guestTagRoom, guestTagMessageID)
	operatorEqual(t, "one durable copy to the admitted person", copy.Durable, true)
	operatorEqual(t, "guest attention", slices.Contains(copy.Mentions, protocol.OperatorID), tagged)
	operatorEqual(t, "a tag never assigns a reply", copy.Assignment == nil, true)
}

func (f guestPersonTagFixture) checkUntaggedPostAndRetry(t *testing.T) {
	t.Helper()
	post := f.taggedPost()
	out := mcpTool(t, f.author, "send", post)
	operatorEqual(t, "post accepted: "+sessionJSON(out), out["broker_outcome"], any(protocol.StageAccepted))
	untagged, _ := out["untagged"].([]any)
	operatorEqual(t, "downgrade identifies the missed attention", slices.Contains(untagged, any("operator@"+f.host.key)), true)
	retry := mcpTool(t, f.author, "send", post)
	operatorEqual(t, "retry repeats the downgrade", sessionJSON(retry["untagged"]), sessionJSON(untagged))
}

func TestPeerRoomTagReachesTheGuestPerson(t *testing.T) {
	f := newGuestPersonTagFixture(t, true)
	out := mcpTool(t, f.author, "send", f.taggedPost())
	operatorEqual(t, "post accepted: "+sessionJSON(out), out["broker_outcome"], any(protocol.StageAccepted))
	operatorEqual(t, "no downgrade", out["untagged"], any(nil))
	f.checkGuestCopy(t, true)
}

func TestPeerRoomTagKeepsThePostForAnOlderGuest(t *testing.T) {
	f := newGuestPersonTagFixture(t, true)
	_, err := f.host.f.db.Exec("UPDATE peer_contacts SET peer_version=? WHERE identity_key=?", int(messaging.ReviewBindVersion), f.host.key)
	operatorNoError(t, err)
	f.checkUntaggedPostAndRetry(t)
	f.checkGuestCopy(t, false)
}

func TestPeerRoomTagReportsAnUnsharedAuthorWithoutACopy(t *testing.T) {
	f := newGuestPersonTagFixture(t, false)
	f.checkUntaggedPostAndRetry(t)
	marker := signedRoomOperator(f.host.f.operatorFixture, roomOperatorMessage("host-marker", guestTagRoom))
	operatorEqual(t, "host operator post is accepted", marker.text("stage"), protocol.StageAccepted)
	f.guest.awaitPersonRoomCopy(guestTagRoom, "host-marker")
	for _, copy := range inboxReadPage(f.guest.f.operatorFixture, 0, 0, 32).Messages {
		if copy.Remote != nil && copy.Remote.MessageID == guestTagMessageID {
			t.Fatalf("unshared author reached the guest: %+v", copy)
		}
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
