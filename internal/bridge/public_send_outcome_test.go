package bridge

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// The operator has plenty of inbox capacity overall, but this sender used
// its own share. The public reply's immediate result must say what happened,
// not merely that the write reached the socket. The original receipt remains.
func TestPublicSendReportsOperatorSenderQuota(t *testing.T) {
	path, _ := startBroker(t)
	a := connectAgent(t, path, "author")
	for i := range store.OperatorSenderMessages {
		id := fmt.Sprintf("fill-%d", i)
		sendTracked(t, a, SendRequest{To: "operator", Text: "pending", MessageID: id})
		assertStage(t, nextFrame(t, a), id, protocol.StageAccepted)
	}
	session := connectMCP(t, a)
	result := call(t, session, "send", map[string]any{"to": "*", "text": "room reply", "message_id": "full"})
	data, err := json.Marshal(result.StructuredContent)
	requireNoError(t, err)
	var fields map[string]any
	requireNoError(t, json.Unmarshal(data, &fields))
	assertEqual(t, "send status", fields["status"], "rejected")
	assertEqual(t, "broker outcome", fields["broker_outcome"], "rejected")
	assertEqual(t, "capacity code", fields["broker_error_code"], protocol.ErrInboxFull)
	assertEqual(t, "sender limit named", strings.Contains(fmt.Sprint(fields["broker_error_detail"]), "operator sender messages"), true)
	f := nextFrame(t, a)
	assertEqual(t, "retained broker error", f.Code, protocol.ErrInboxFull)
	assertEqual(t, "retained correlation", f.MessageID, "full")
}

func TestPublicSendReportsAcceptedExclusions(t *testing.T) {
	c, remote := pipeClient(t)
	c.protocolVersion = protocol.Version
	done := make(chan error, 1)
	go func() { done <- sendOutcomeWire(remote) }()
	out := sendTracked(t, c, SendRequest{To: "*", Room: "alpha", Text: "reply", MessageID: "public"})
	requireNoError(t, <-done)
	assertEqual(t, "broker outcome", out.BrokerOutcome, "accepted")
	assertEqual(t, "excluded agents", fmt.Sprint(out.Excluded), "[stalled]")
	assertEqual(t, "no recipient delivery confirmation", out.DeliveryConfirmed, false)
	assertEqual(t, "late recipient error remains", nextFrame(t, c).Code, protocol.ErrRecipientDisconnected)
	assertEqual(t, "unrelated refusal remains", nextFrame(t, c).MessageID, "unrelated")
	assertStage(t, nextFrame(t, c), "public", protocol.StageAccepted)
}

func sendOutcomeWire(remote net.Conn) error {
	var request protocol.Message
	_ = remote.SetDeadline(time.Now().Add(4 * time.Second))
	if err := protocol.ReadFrame(bufio.NewReader(remote), &request); err != nil {
		return err
	}
	frames := []protocol.Message{
		{Type: protocol.TypeError, Code: protocol.ErrRecipientDisconnected, AgentID: "other", MessageID: request.MessageID},
		{Type: protocol.TypeError, Code: protocol.ErrInboxFull, MessageID: "unrelated"},
		{Type: protocol.TypeAck, Stage: protocol.StageAccepted, MessageID: request.MessageID, Excluded: []string{"stalled"}, Durable: true},
	}
	for _, frame := range frames {
		if err := protocol.WriteFrame(remote, frame); err != nil {
			return err
		}
	}
	return nil
}
