package chat

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestOpeningARoomDoesNotMarkAnUnrenderedTag(t *testing.T) {
	m := waitingFor(tagsIn("studio", 1, "codex"))
	m.selectView(roomKey("studio"))
	if seen, ok := m.seenNow(); ok && seen.Seq >= m.waiting.list[0].Through {
		t.Fatalf("reported tag %d seen before the room transcript loaded", seen.Seq)
	}
}

func TestTheWaitingListCanRecoverAfterABrokerReadFails(t *testing.T) {
	m := waitingFor()
	m.waiting.stale = true
	m.waitingFollowUp()
	if !m.waiting.inFlight {
		t.Fatal("the waiting list was not requested")
	}
	m.waitingResult(pendingRequest{}, protocol.Message{Type: protocol.TypeError, Code: protocol.ErrInternal})

	m.waiting.stale = true
	m.waitingFollowUp()
	if !m.waiting.inFlight {
		t.Fatal("a later room event did not retry the failed read")
	}
}
