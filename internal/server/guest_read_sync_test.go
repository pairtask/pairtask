//go:build linux

package server

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A guest addresses the host room. The host chooses the actual readers.
// Their receipts must clear before the next directory can cross the link.
func TestGuestRoomReadReachesDirectory(t *testing.T) {
	const room = "engineering"
	sides := newInstantPair(t).sides()
	worker := &sessionProbe{operatorPeer: sides[1].f.peer("worker", protocol.Version)}
	host, guest, local := remoteRoomPairFrom(t, sides, room, "worker")
	post := roomMessage("guest-agent-post", "")
	post["workspace"], post["room"] = guest.key, room
	operatorEqual(t, "accepted", roomSend(worker, post).text("stage"), "accepted")
	got := nextMessage(local)
	roomAcknowledge(local, got.MessageID)
	host.shareRemoteAgents(t, "local")
	awaitGuestReadAndDirectory(t, host, guest)
}

func awaitGuestReadAndDirectory(t *testing.T, host, guest instantSide) {
	t.Helper()
	var reads int
	var directory []string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		operatorNoError(t, guest.f.db.QueryRow("SELECT count(*) FROM peer_agent_acks WHERE contact=? AND message_id='guest-agent-post' AND agent='local'", guest.key).Scan(&reads))
		var err error
		directory, err = guest.f.st.PeerMessages().PeerDirectory(t.Context(), guest.key)
		operatorNoError(t, err)
		pending, err := host.f.st.PeerMessages().PendingAgentReads(t.Context(), host.key, 16)
		operatorNoError(t, err)
		if reads == 1 && len(pending) == 0 && len(directory) == 1 && directory[0] == "local" {
			return
		}
	}
	t.Fatalf("guest stored %d reads, directory %v", reads, directory)
}
