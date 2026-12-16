package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

func TestEveryoneReadBeforeAgentImport(t *testing.T) {
	f := namespaceFixture(t)
	ctx := context.Background()
	pm := f.db.PeerMessages()
	m := messageWire("shared", 1)
	m.To = []string{"recipient"}
	m.Operator = true
	a, err := pm.Accept(ctx, f.key, m, messageAt)
	pairOK(t, err)
	pairEqual(t, a.Stored, true)
	ids := []string{m.ID}
	n, err := pm.MarkRead(ctx, f.key, ids, messageAt.Add(time.Minute))
	pairOK(t, err)
	pairEqual(t, n, 1)
	n, _, err = pm.Ack(ctx, f.key, store.AckSelector{IDs: ids}, messageAt.Add(2*time.Minute))
	pairOK(t, err)
	pairEqual(t, n, 1)
	later := messageAt.Add(365 * 24 * time.Hour)
	pairOK(t, pm.Collect(ctx, later))
	var body string
	pairOK(t, f.raw.QueryRow("SELECT text FROM peer_messages WHERE message_id='shared'").Scan(&body))
	pairEqual(t, body, m.Text)
	pending, err := f.db.PendingImports(ctx, 10)
	pairOK(t, err)
	pairEqual(t, len(pending), 1)
	_, err = f.db.ImportRemote(ctx, pending[0], 1, later)
	pairOK(t, err)
	got, err := f.db.ClaimPendingFor(ctx, protocol.Recipient{AgentID: "recipient", SessionID: "online"}, 12)
	pairOK(t, err)
	pairEqual(t, len(got), 1)
	pairEqual(t, got[0].Remote.MessageID, m.ID)
}

func TestEveryoneRefusesEitherFullQueue(t *testing.T) {
	for _, lane := range []string{"person", "agents"} {
		t.Run(lane, func(t *testing.T) {
			f := namespaceFixture(t)
			pm := f.db.PeerMessages()
			ctx := context.Background()
			fill := messageWire("fill", 1)
			if lane == "agents" {
				fill.To = []string{"recipient"}
			}
			a, err := pm.Accept(ctx, f.key, fill, messageAt)
			pairOK(t, err)
			pairEqual(t, a.Stored, true)
			_, err = f.raw.Exec("UPDATE peer_messages SET text_bytes=? WHERE message_id='fill'", messaging.UnreadBytes)
			pairOK(t, err)
			shared := messageWire("both", 2)
			shared.To = []string{"recipient"}
			shared.Operator = true
			a, err = pm.Accept(ctx, f.key, shared, messageAt)
			pairOK(t, err)
			pairEqual(t, a.Refusal, messaging.Refuse(messaging.ReasonInboxFull))
			var n int
			pairOK(t, f.raw.QueryRow("SELECT count(*) FROM remote_imports WHERE remote_id='both'").Scan(&n))
			pairEqual(t, n, 0)
		})
	}
}
