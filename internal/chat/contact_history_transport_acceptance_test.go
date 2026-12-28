package chat

import (
	"bufio"
	"context"
	"net"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestContactHistoryChatAcceptanceNegotiatesSessionVersion(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	received := make(chan protocol.Message, 1)
	serverErr := make(chan error, 1)
	go func() {
		var req protocol.Message
		if err := protocol.ReadFrame(bufio.NewReader(server), &req); err != nil {
			serverErr <- err
			return
		}
		received <- req
		serverErr <- protocol.WriteFrame(server, protocol.Message{Type: protocol.TypeOperatorSession, RequestID: "open", Session: &protocol.SessionInfo{SessionID: "history-session", Epoch: "history-broker", Capabilities: protocol.SessionCapabilities}})
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	transport, _, err := openSession(ctx, client)
	if err != nil {
		t.Fatal(err)
	}
	defer transport.Close()
	if err := <-serverErr; err != nil {
		t.Fatal(err)
	}
	req := <-received
	if req.ProtocolVersion != SessionVersion || SessionVersion != protocol.SpacePeopleVersion {
		t.Fatalf("session_open protocol_version=%d, want %d (space tabs)", req.ProtocolVersion, protocol.SpacePeopleVersion)
	}
	if protocol.Version != protocol.AgentMentionsVersion {
		t.Fatalf("current protocol=%d, want %d", protocol.Version, protocol.AgentMentionsVersion)
	}
	if protocol.RemoteLeaveVersion != 36 {
		t.Fatalf("remote leave compatibility version changed to %d", protocol.RemoteLeaveVersion)
	}
	if protocol.ConsentVersion != 24 {
		t.Fatalf("consent compatibility version changed to %d", protocol.ConsentVersion)
	}
}
