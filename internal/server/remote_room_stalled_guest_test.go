//go:build linux

package server

import (
	"fmt"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

func TestGuestRoomReplyPastFullLocalInboxReview(t *testing.T) {
	sides := newInstantPair(t).sides()
	remote := &sessionProbe{operatorPeer: sides[1].f.peer("worker", protocol.Version)}
	host, guest, local := remoteRoomPairFrom(t, sides, "engineering", "worker")
	f := host.f.operatorFixture
	stalled, _ := roomPeer(f, "stalled", protocol.Version, "engineering")
	filler, _ := roomPeer(f, "filler", protocol.Version)
	for i := 0; i < store.MaxPendingMessages; i++ {
		roomRecipients(t, roomSend(filler, roomMessage(fmt.Sprintf("fill-%d", i), "stalled")), "stalled")
		stalled.frame()
	}
	post := roomMessage("guest-room-post", "")
	post["workspace"], post["room"] = guest.key, "engineering"
	operatorEqual(t, "guest accepted", roomSend(remote, post).text("stage"), "accepted")
	got := nextMessage(local)
	operatorEqual(t, "healthy local received guest post", got.Room, "engineering")
}
