//go:build linux

package server

import (
	"bufio"
	"net"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A route change is allowed to wait on the directory, not to stall the
// broker's unrelated operator requests while it finds the selected route.
func TestLiveUseSpaceDoesNotBlockOperatorStatus(t *testing.T) {
	p := newAutoPair(t)
	n, other := p.low, p.high
	before := topologyContact(t, n, other)
	p.directory.mu.Lock()
	p.directory.blocked = other.key
	p.directory.mu.Unlock()
	select {
	case <-p.directory.entered:
	default:
	}
	connect := operatorDial(t, n.operator)
	connect.write(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpUseSpace, ContactKey: other.key, ContactEpoch: before.PairingEpoch, ContactSpace: autoSpaceID, MessageID: "slow-live-space-choice"})
	select {
	case <-p.directory.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("Connect did not start the actual directory lookup")
	}
	// Use another authenticated socket, not another operator chat session.
	status, err := net.DialTimeout("unix", n.operator, time.Second)
	operatorNoError(t, err)
	defer status.Close()
	operatorNoError(t, status.SetDeadline(time.Now().Add(time.Second)))
	operatorNoError(t, protocol.WriteFrame(status, protocol.Message{Type: protocol.TypeStatus}))
	var out protocol.Message
	if err := protocol.ReadFrame(bufio.NewReader(status), &out); err != nil {
		t.Fatalf("unrelated status blocked by live Connect's directory lookup: %v", err)
	}
	operatorEqual(t, "status responded", out.Type, protocol.TypeStatus)
}
