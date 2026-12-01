package bridge

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// An agent's send to a paired workspace's operator (#511): the broker's
// accepted stage says when that workspace's inbox holds off earlier
// messages, and the send's own result carries it, so the agent isn't left
// with "written" alone.

// heldWire reads the send and answers its accepted stage, with held when
// there is one.
func heldWire(remote net.Conn, frames chan<- protocol.Message, held *protocol.HeldView) error {
	_ = remote.SetDeadline(time.Now().Add(4 * time.Second))
	var request protocol.Message
	if err := protocol.ReadFrame(bufio.NewReader(remote), &request); err != nil {
		return err
	}
	frames <- request
	return json.NewEncoder(remote).Encode(protocol.Message{Type: protocol.TypeAck, Stage: protocol.StageAccepted, MessageID: request.MessageID,
		Durable: true, ContactHeld: held})
}

func sendToWorkspace(t *testing.T, held *protocol.HeldView) (SendResult, protocol.Message) {
	t.Helper()
	c, remote := pipeClient(t)
	c.protocolVersion = protocol.Version
	frames, done := make(chan protocol.Message, 1), make(chan error, 1)
	go func() { done <- heldWire(remote, frames, held) }()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	out, err := c.SendMessage(ctx, SendRequest{To: "operator", Workspace: "siamion-home-desktop", Text: "design check", MessageID: "to-their-operator"})
	requireNoError(t, err)
	requireNoError(t, <-done)
	return out, <-frames
}

func TestASendToAWorkspaceSaysWhenItsInboxHoldsTheMessages(t *testing.T) {
	since := time.Date(2026, 11, 30, 10, 34, 0, 0, time.UTC)
	out, sent := sendToWorkspace(t, &protocol.HeldView{Reason: protocol.HeldInboxFull, Queued: 11, Since: since})
	assertEqual(t, "the broker never receives contact_held", sent.ContactHeld == nil, true)
	assertEqual(t, "status", out.Status, "written")
	if out.Held == nil {
		t.Fatal("the send result lost the hold: the agent sees only written")
	}
	assertEqual(t, "reason", out.Held.Reason, protocol.HeldInboxFull)
	assertEqual(t, "queued", out.Held.Queued, 11)
	assertEqual(t, "since", out.Held.Since.Equal(since), true)
}

func TestASendToAWorkspaceWithRoomCarriesNoHold(t *testing.T) {
	out, _ := sendToWorkspace(t, nil)
	assertEqual(t, "held", out.Held == nil, true)
	raw, err := json.Marshal(out)
	requireNoError(t, err)
	var fields map[string]any
	requireNoError(t, json.Unmarshal(raw, &fields))
	_, present := fields["held"]
	assertEqual(t, "held left out of the result", present, false)
}
