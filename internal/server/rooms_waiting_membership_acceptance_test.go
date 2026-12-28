//go:build linux

package server

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestWaitingRoomsFollowTheCurrentPersonMembership(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	host, guest := sides[0], sides[1]
	author, _ := roomPeer(host.f.operatorFixture, "author", protocol.Version, room)
	host.shareRemoteAgents(t, "author")
	host.personRoomChange("add_person", room)
	tagRoom(t, author, tagPost{"unread-old-tag", room, "operator@" + host.key})
	guest.awaitPersonRoomCopy(room, "unread-old-tag")
	waiting := oneWaits(t, waitingRooms(guest.f.operatorFixture, nil))
	operatorEqual(t, "tag in the active membership", waiting.Tags, 1)

	guest.personRoomChange("leave_hosted", room)
	waitForGuestExit(t, host, room, "")
	operatorEqual(t, "an unread historical tag doesn't keep a room open", len(waitingRooms(guest.f.operatorFixture, nil)), 0)

	host.personRoomChange("add_person", room)
	out := roomSend(author, roomScope("rejoined-copy", room))
	operatorEqual(t, "ordinary copy after rejoin accepted", out.text("stage"), protocol.StageAccepted)
	guest.awaitPersonRoomCopy(room, "rejoined-copy")
	waiting = oneWaits(t, waitingRooms(guest.f.operatorFixture, nil))
	operatorEqual(t, "rejoining marks a fresh addition", waiting.AddedAt != nil, true)
	operatorEqual(t, "old tags don't return in the new membership", waiting.Tags, 0)
}
