package store_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// If every member here is full, the room copy stays pending. One free
// slot lets it settle, and freeing another later cannot replay it (#715).
func TestGuestAgentRoomRetryAfterAllFull(t *testing.T) {
	db, contact := messageFixture(t)
	ctx := context.Background()
	members := []string{"first", "second"}
	routingRegister(t, db, members...)
	_, err := db.PeerMessages().Share(ctx, contact, members, messageAt)
	pairOK(t, err)
	for n, agent := range members {
		for i := range store.MaxPendingMessages {
			id := fmt.Sprintf("%s-%d", agent, i)
			(routingLocalSender{db, agent}).persist(t, id, uint64(n*store.MaxPendingMessages+i+1))
		}
	}
	m := messageWire("room-copy", 1)
	m.From, m.To, m.Room = "remote-sender", members, copyRoom
	_, err = db.PeerMessages().Accept(ctx, contact, m, messageAt)
	pairOK(t, err)
	imp := pendingGuestCopy(t, db)
	_, err = db.ImportRemote(ctx, imp, 100, messageAt)
	if !errors.Is(err, store.ErrInboxFull) {
		t.Fatalf("all members full: %v", err)
	}
	pairEqual(t, pendingGuestCopy(t, db).LocalID, imp.LocalID)

	freeGuestSlot(t, db, "second")
	got, err := db.ImportRemote(ctx, imp, 101, messageAt)
	pairOK(t, err)
	pairEqual(t, got.State, store.ImportImported)
	pairEqual(t, len(got.Recipients), 1)
	pairEqual(t, got.Recipients[0].AgentID, "second")
	routingSameAgents(t, got.Excluded, []string{"first"})
	routingSameAgents(t, got.Msg.Group, members)

	freeGuestSlot(t, db, "first")
	replay, err := db.ImportRemote(ctx, imp, 102, messageAt)
	pairOK(t, err)
	pairEqual(t, replay.Changed, false)
	checkGuestCopies(t, db, got.Msg.MessageID, "first", 0)
	checkGuestCopies(t, db, got.Msg.MessageID, "second", 1)
}

func pendingGuestCopy(t *testing.T, db *store.Store) store.RemoteImport {
	t.Helper()
	pending, err := db.PendingImports(context.Background(), 100)
	pairOK(t, err)
	pairEqual(t, len(pending), 1)
	return pending[0]
}

func freeGuestSlot(t *testing.T, db *store.Store, agent string) {
	t.Helper()
	r := protocol.Recipient{AgentID: agent, SessionID: "session-" + agent}
	for _, stage := range []string{protocol.StageAdapterReceived, protocol.StageAgentAcknowledged} {
		_, err := db.Acknowledge(context.Background(), store.Acknowledgment{
			MessageID: agent + "-0", Recipient: r, Stage: stage, ProtocolVersion: 12,
		})
		pairOK(t, err)
	}
}

func checkGuestCopies(t *testing.T, db *store.Store, id, agent string, want int) {
	t.Helper()
	r := protocol.Recipient{AgentID: agent, SessionID: "new-" + agent}
	rows, err := db.ClaimPendingFor(context.Background(), r, protocol.Version)
	pairOK(t, err)
	n := 0
	for _, row := range rows {
		if row.MessageID == id {
			n++
		}
	}
	pairEqual(t, n, want)
}
