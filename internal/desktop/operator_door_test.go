package desktop_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/bridge"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/chatcmd"
	"github.com/pairtask/pairtask/internal/desktop"
	"github.com/pairtask/pairtask/internal/personkey"
	"github.com/pairtask/pairtask/internal/protocol"
)

// The terminal chat's door (#629): a private socket for this same user,
// served by the copy that owns the node.

// chatSession opens the chat's own operator session on dir's node.
func chatSession(t *testing.T, dir string) chat.Transport {
	t.Helper()
	tr, info, err := chat.SocketDialer(desktop.OperatorSocketPath(dir), 5*time.Second)(context.Background())
	if err != nil {
		t.Fatal("the chat can't open its session on the node:", err)
	}
	t.Cleanup(func() { tr.Close() })
	if len(info.Capabilities) == 0 {
		t.Fatal("the session offers no capabilities")
	}
	return tr
}

// nextEvent is the next frame of kind on the session, within 5 s.
func nextEvent(t *testing.T, tr chat.Transport, kind string) protocol.Message {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case m, ok := <-tr.Incoming():
			if !ok {
				t.Fatal("the session closed while waiting for " + kind)
			}
			if m.Type == kind {
				return m
			}
		case <-deadline:
			t.Fatal("no " + kind + " arrived")
		}
	}
}

func textPayload(text string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"text": text})
	return b
}

func TestOperatorDoorIsPrivateAndServesTheChatSession(t *testing.T) {
	dir := shortDir(t)
	n := ownerOf(t, dir)
	defer n.Close()
	path := desktop.OperatorSocketPath(dir)
	eventually(t, "the operator door opens", func() bool { _, err := os.Stat(path); return err == nil })
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0o600 {
		t.Fatalf("door mode %v, want a 0600 socket", info.Mode())
	}
	tr := chatSession(t, dir)
	// The chat takes its first snapshot, as it does on opening; events
	// follow from there.
	if _, err := tr.Request(protocol.Message{Type: protocol.TypeOperatorSnapshot}); err != nil {
		t.Fatal(err)
	}
	if snap := nextEvent(t, tr, protocol.TypeOperatorSnapshot); snap.Snapshot == nil {
		t.Fatal("the node answered the chat's snapshot with none")
	}
	// A message an agent on this Mac sends the person reaches the open chat.
	agent := macAgent(t, dir, "claude-code")
	send(t, agent, bridge.SendRequest{To: "operator", Text: "from the app's agent"})
	nextEvent(t, tr, protocol.TypeEvent)
}

func TestOperatorDoorTakesASignedSendFromTheNodesOwnKeys(t *testing.T) {
	dir := shortDir(t)
	n := ownerOf(t, dir)
	defer n.Close()
	socket := desktop.OperatorSocketPath(dir)
	eventually(t, "the operator door opens", func() bool { _, err := os.Stat(socket); return err == nil })
	macAgent(t, dir, "claude-code")
	keys := filepath.Join(dir, desktop.PersonDir)
	if _, err := personkey.Create(keys); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	seal, err := chatcmd.Sealer(ctx, socket, keys)
	if err != nil {
		t.Fatal("the node's own keys can't sign:", err)
	}
	send := protocol.Message{Type: protocol.TypeOperatorSend, MessageID: "signed-from-terminal", To: "claude-code",
		Payload: textPayload("signed"), Durable: true, AckRequested: true}
	send.Seal = seal(send)
	resp, err := chatcmd.Request(ctx, socket, send)
	if err != nil || resp.Type != protocol.TypeAck {
		t.Fatalf("signed send: %+v, %v", resp, err)
	}
	send.MessageID, send.Payload = "tampered", textPayload("another text under the same seal")
	resp, err = chatcmd.Request(ctx, socket, send)
	if err != nil || resp.Type != protocol.TypeError {
		t.Fatalf("a seal that signs another message was accepted: %+v, %v", resp, err)
	}
}

func TestOperatorDoorNeverRemovesWhatIsNotASocket(t *testing.T) {
	dir := shortDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := desktop.OperatorSocketPath(dir)
	if err := os.WriteFile(path, []byte("someone's file"), 0o600); err != nil {
		t.Fatal(err)
	}
	n := ownerOf(t, dir)
	defer n.Close()
	macAgent(t, dir, "claude-code") // the node itself runs and serves agents
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "someone's file" {
		t.Fatalf("the file in the door's way was touched: %q, %v", got, err)
	}
}

func TestOperatorDoorReopensForTheNextOwner(t *testing.T) {
	dir := shortDir(t)
	first := ownerOf(t, dir)
	path := desktop.OperatorSocketPath(dir)
	eventually(t, "the first owner's door opens", func() bool { _, err := os.Stat(path); return err == nil })
	chatSession(t, dir)
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := chat.SocketDialer(path, time.Second)(context.Background()); err == nil {
		t.Fatal("a stopped node still serves the chat")
	}
	second := ownerOf(t, dir)
	defer second.Close()
	eventually(t, "the next owner serves the chat", func() bool {
		tr, _, err := chat.SocketDialer(path, time.Second)(context.Background())
		if err == nil {
			tr.Close()
		}
		return err == nil
	})
}
