//go:build linux

package server

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A fresh explicit Unpair while Connect is waiting on a route lookup
// must win over the older asynchronous Connect. Neither an old intent
// nor an old worker's successful dial may undo the newer decision.
func TestLaterExplicitUnpairWinsOverPendingSpaceConnect(t *testing.T) {
	p := newAutoPair(t)
	n, other := p.low, p.high
	contactChange(t, n, other, protocol.ContactOpUnpair)
	detached := topologyContact(t, n, other)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if topologyContact(t, other, n).PeerState == "unpaired" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	operatorEqual(t, "other learned first detach", topologyContact(t, other, n).PeerState, "unpaired")
	// Lock the isolated directory before admitting Connect. This holds its
	// actual address lookup, not the broker Run goroutine or the database.
	p.directory.mu.Lock()
	locked := true
	defer func() {
		if locked {
			p.directory.mu.Unlock()
		}
	}()
	conn := operatorDial(t, n.operator)
	conn.write(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpUseSpace, ContactKey: other.key, ContactEpoch: detached.PairingEpoch, ContactSpace: autoSpaceID, MessageID: "connect-before-later-unpair"})
	deadline = time.Now().Add(2 * time.Second)
	seen := false
	for time.Now().Before(deadline) {
		var count int
		operatorNoError(t, n.db.QueryRow("SELECT count(*) FROM operator_audit WHERE message_id=?", "connect-before-later-unpair").Scan(&count))
		if count == 1 {
			seen = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !seen {
		t.Fatal("Connect not admitted")
	}
	out := n.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpUnpair, ContactKey: other.key, ContactEpoch: detached.PairingEpoch, ContactConfirm: other.key, MessageID: "later-explicit-unpair"})
	operatorEqual(t, "new explicit Unpair accepted while lookup pending", out.Type, protocol.TypeOperatorContactResult)
	p.directory.mu.Unlock()
	locked = false
	operatorNoError(t, conn.SetReadDeadline(time.Now().Add(12*time.Second)))
	var answer protocol.Message
	operatorNoError(t, protocol.ReadFrame(conn.r, &answer))
	if epoch := spaceContactEpoch(t, n, other); epoch != 0 {
		t.Fatalf("older Connect (%s) undid later explicit Unpair, new epoch %d", answer.Type, epoch)
	}
	view := topologyContact(t, n, other)
	operatorEqual(t, "later explicit unpair still displayed", view.State, protocol.LinkUnpaired)
}
