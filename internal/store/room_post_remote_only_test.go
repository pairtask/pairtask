package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// operatorRoomPost persists the operator's post to copyRoom with nobody
// here to get it, as the hub hands one over.
func operatorRoomPost(t *testing.T, db *store.Store, id string) error {
	t.Helper()
	ctx := context.Background()
	audit, err := db.RecordOperatorAudit(ctx, store.OperatorAudit{Action: "send", PrincipalUID: 1000, MessageID: id, Result: "pending"})
	pairOK(t, err)
	msg := protocol.Message{Type: protocol.TypeMsg, MessageID: id, Seq: 1, TS: &messageAt, From: protocol.OperatorID, To: protocol.Broadcast,
		Room: copyRoom, Origin: protocol.OriginOperator, Payload: []byte(`{"text":"anyone there?"}`), Durable: true, AckRequested: true}
	_, err = db.PersistOperatorSend(ctx, store.OperatorMessage{Msg: msg, Scope: store.OperatorScope{Kind: store.ScopeAll}, AuditID: audit, NeedsReach: true})
	return err
}

// A room whose members are all on other machines takes the operator's
// post: nobody here gets it, and its copy goes to them (#663).
func TestOperatorRoomPostReachesOnlyRemoteMembers(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	pairOK(t, operatorRoomPost(t, f.db, "remote-only"))
	pairEqual(t, f.staged(t, f.contacts[0]), 1)
}

// With nobody here and nobody elsewhere, the post reaches no one: refused,
// and nothing is kept.
func TestOperatorRoomPostToNobodyIsRefused(t *testing.T) {
	f := newRoomCopyFixture(t, 0)
	if err := operatorRoomPost(t, f.db, "nobody"); !errors.Is(err, store.ErrNoRoomReach) {
		t.Fatalf("post to an empty room: %v", err)
	}
	var kept int
	pairOK(t, f.raw.QueryRow(`SELECT COUNT(*) FROM messages`).Scan(&kept))
	pairEqual(t, kept, 0)
}
