package store

import (
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// A relayed agent author is named with its workspace even when that
// workspace gave itself no name: never "agent@".
func TestRelayedAgentLabelFallsBackToTheKey(t *testing.T) {
	key := "sha256:" + "d4" + "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	if got := agentLabel(messaging.RoomAuthor{Contact: key, Label: "lab", Agent: "tester"}); got != "tester@lab" {
		t.Fatalf("named: %q", got)
	}
	if got, want := agentLabel(messaging.RoomAuthor{Contact: key, Agent: "tester"}), "tester@"+protocol.ShortKey(key); got != want {
		t.Fatalf("unnamed: %q, want %q", got, want)
	}
}
