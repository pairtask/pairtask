package hub

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// #622 with #437: the broker refuses expected_by on a paired send without
// to, a room post or an answer, and keeps it on a named request.
func TestDeadlineRefusedWithoutRecipient(t *testing.T) {
	due := time.Now().Add(time.Hour)
	for name, msg := range map[string]protocol.Message{
		"room post": {Workspace: "studio", Room: "engineering", Durable: true, ExpectedBy: &due},
		"answer":    {Workspace: "studio", InReplyTo: "parent", Durable: true, ExpectedBy: &due},
	} {
		if rerr := checkDeadline(msg, protocol.RequestDeadlineVersion); rerr == nil {
			t.Fatalf("%s: accepted expected_by", name)
		}
	}
	named := protocol.Message{Workspace: "studio", To: "worker", Durable: true, ExpectedBy: &due}
	if rerr := checkDeadline(named, protocol.RequestDeadlineVersion); rerr != nil {
		t.Fatalf("named request refused: %v", rerr)
	}
}
