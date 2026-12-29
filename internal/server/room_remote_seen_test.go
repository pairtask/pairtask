//go:build linux

package server

import (
	"fmt"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// remoteSeen is who saw the host's post on other machines, as the host's
// chat reads it: from the snapshot, then from the history.
func (f *guestClaimRoomFixture) remoteSeen(t *testing.T, session *sessionProbe) string {
	t.Helper()
	got, _ := session.request(protocol.TypeOperatorSnapshot, nil)
	snapshot := sessionDecode[protocol.OperatorSnapshot](t, got, "snapshot")
	operatorEqual(t, "one message sent", len(snapshot.RecentSent), 1)
	entries := chatReads(t, f.guests[0].host)
	operatorEqual(t, "one message in the history", len(entries), 1)
	return fmt.Sprint(snapshot.RecentSent[0].RemoteSeen, entries[0].RemoteSeen)
}

// The host's chat hears which agents on other machines saw a room's post,
// also when they claim nothing.
func TestRoomPostSaysWhoSawItOnOtherMachines(t *testing.T) {
	f := openGuestClaimRoom(t, 2)
	f.post(t)
	session := sessionOpen(f.host.operatorFixture)
	defer session.Close()
	operatorEqual(t, "nobody yet", f.remoteSeen(t, session), "[] []")
	reader := f.guests[1]
	for _, stage := range []string{protocol.StageAdapterReceived, protocol.StageAgentAcknowledged} {
		reader.worker.send(map[string]any{"type": protocol.TypeAck, "message_id": reader.parent, "stage": stage})
	}
	want := fmt.Sprint([]protocol.RemoteReader{{AgentID: guestClaimAgent, Workspace: reader.host.key, PairingEpoch: 1}})
	for heard := false; !heard; { // the open chat is told, and reads again
		heard = len(claimsChanged(t, []sessionWire{session.frame()})) > 0
	}
	operatorEqual(t, "after the acknowledgment", f.remoteSeen(t, session), want+" "+want)
}
