package bridge

import (
	"bufio"
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Prior brokers understand local room_leave but would ignore workspace.
func TestHostedLeaveNeverReachesALocalOnlyBroker(t *testing.T) {
	c, remote := pipeClient(t)
	c.protocolVersion = 35
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	first := make(chan protocol.Message, 1)
	go func() {
		var m protocol.Message
		_ = remote.SetReadDeadline(time.Now().Add(2 * time.Second))
		_ = protocol.ReadFrame(bufio.NewReader(remote), &m)
		first <- m
	}()
	_, err := c.Room(ctx, protocol.Message{Type: protocol.TypeRoomLeave, Room: "studio", Workspace: "home"})
	assertErrorContains(t, err, "upgrade")
	_, err = c.SendMessage(ctx, SendRequest{To: "peer", Text: "still usable", MessageID: "first-on-wire"})
	requireNoError(t, err)
	assertEqual(t, "first frame", (<-first).MessageID, "first-on-wire")
}
