//go:build linux

package server

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestDeletedRoomsKeepTagHistoryWithoutAnActiveNotice(t *testing.T) {
	f := roomFixture(t)
	author, _ := roomPeer(f, "alpha-one", protocol.Version)
	tagRoom(t, author, tagPost{"before-delete", "alpha", protocol.OperatorID})
	operatorEqual(t, "active notice", oneWaits(t, waitingRooms(f, nil)).Tags, 1)

	roomChange(f, "delete", "", "alpha")
	operatorEqual(t, "deleted room has no live notice", len(waitingRooms(f, nil)), 0)
	operatorEqual(t, "old post is still in history", f.count("messages"), 1)

	roomChange(f, "create", "", "alpha")
	roomChange(f, "add", "alpha-one", "alpha")
	operatorEqual(t, "reusing the name does not revive an old notice", len(waitingRooms(f, nil)), 0)
	tagRoom(t, author, tagPost{"after-recreate", "alpha", protocol.OperatorID})
	latest := oneWaits(t, waitingRooms(f, nil))
	operatorEqual(t, "only the new post tags this room", latest.Tags, 1)
	operatorEqual(t, "new post is reported", latest.ThroughID, "after-recreate")
}
