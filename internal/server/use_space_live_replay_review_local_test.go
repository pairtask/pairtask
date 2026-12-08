//go:build linux

package server

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// The same use_space operation can start as a live route switch, then be
// retransmitted on the same epoch's tombstone. That retry is not a fresh
// Connect. The operator's later Unpair must stay in force.
func TestLiveSpaceSwitchReplayCannotUndoLaterUnpair(t *testing.T) {
	p := newAutoPair(t)
	n, other := p.low, p.high
	before := topologyContact(t, n, other)
	choice := routeChoice{before.PairingEpoch, autoSpaceID, "original-live-switch"}
	first := useSpaceRoute(t, n, other, choice)
	operatorEqual(t, "original live switch accepted", first.text("type"), protocol.TypeOperatorContactResult)
	contactChange(t, n, other, protocol.ContactOpUnpair)
	assertNoConnectIntent(t, n, other)
	// Hold the address directory so we can observe admission before a
	// potential reconnect worker has made or refused its new pairing.
	p.directory.mu.Lock()
	defer p.directory.mu.Unlock()
	conn := operatorDial(t, n.operator)
	conn.write(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpUseSpace, ContactKey: other.key, ContactEpoch: before.PairingEpoch, ContactSpace: autoSpaceID, MessageID: choice.id})
	// A second request to the Run goroutine must see the replay already
	// admitted. Original operation's audit exists, so count its retry below.
	awaitConnectAuditCount(t, n, choice.id, 2)
	operatorEqual(t, "Run remains responsive", n.send(protocol.Message{Type: protocol.TypeStatus}).Type, protocol.TypeStatus)
	assertNoConnectIntent(t, n, other)
}

func awaitConnectAuditCount(t *testing.T, n autoNode, id string, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var count int
		operatorNoError(t, n.db.QueryRow("SELECT count(*) FROM operator_audit WHERE message_id=? AND action='contact use_space'", id).Scan(&count))
		if count >= want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("retry not admitted")
}
