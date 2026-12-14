package messaging_test

import (
	"testing"
	"time"

	m "github.com/pairtask/pairtask/internal/peer/messaging"
)

func TestRemoteRoomLeaveFrames(t *testing.T) {
	if m.RoomLeaveVersion != 17 {
		t.Fatal("remote leave must be negotiated at v17")
	}
	at := time.Date(2026, 12, 14, 1, 2, 3, 456000000, time.UTC)
	leave := m.RoomLeave{Room: "studio", Agent: "worker", Seq: 7, At: at}
	checkJoinFrame(t, joinVector(42, "studio", "worker", "7", joinTime), leave, m.EncodeRoomLeave, m.DecodeRoomLeave)
	for _, reason := range []string{"", "stale", "not_member"} {
		reply := m.RoomLeaveReply{Room: "studio", Agent: "worker", Seq: 7, Reason: reason}
		checkJoinFrame(t, joinVector(43, "studio", "worker", "7", reason), reply, m.EncodeRoomLeaveReply, m.DecodeRoomLeaveReply)
	}
}
