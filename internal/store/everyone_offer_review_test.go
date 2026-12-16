package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

func TestEveryoneHeldAcrossVersionChange(t *testing.T) {
	f := newOperatorContactFixture(t)
	ctx := context.Background()
	pm := f.db.PeerMessages()
	send := func(id string, both bool) error {
		_, err := f.db.OperatorContactSend(ctx, store.ContactSend{OperationID: id, Contact: f.contact, Text: "question", To: []string{"worker"}, Operator: both, AuditID: f.audit(t, contactAuditInput{"send", id}), Now: messageAt})
		return err
	}
	version := func(v int) {
		t.Helper()
		_, err := f.raw.Exec("UPDATE peer_contacts SET peer_version=? WHERE identity_key=?", v, f.contact)
		pairOK(t, err)
	}
	version(19)
	if send("old", true) == nil {
		t.Fatal("queued everyone for a v19 peer")
	}
	version(20)
	pairOK(t, send("shared", true))
	pairOK(t, send("shared", true))
	if err := send("shared", false); !errors.Is(err, messaging.ErrConflict) {
		t.Fatalf("changed audience replay: %v", err)
	}
	limit := messaging.SessionLimit
	limit.Version = 19
	rows, err := pm.Offer(ctx, f.contact, messageAt, limit)
	pairOK(t, err)
	pairEqual(t, len(rows), 0)
	limit.Version = 20
	rows, err = pm.Offer(ctx, f.contact, messageAt, limit)
	pairOK(t, err)
	pairEqual(t, len(rows), 1)
	pairEqual(t, rows[0].Operator, true)
	pairEqual(t, rows[0].ID, "shared")
}
