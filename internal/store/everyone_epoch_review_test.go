package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/pairtask/pairtask/internal/store"
)

func TestEveryonePrivateRetryRefusedAtEnqueue(t *testing.T) {
	f := newOperatorContactFixture(t)
	ctx := context.Background()
	const id = "lost-before-enqueue"
	send := func(epoch int64) error {
		_, err := f.db.OperatorContactSend(ctx, store.ContactSend{OperationID: id, Contact: f.contact, Text: "private", Epoch: epoch, AuditID: f.audit(t, contactAuditInput{"send", id}), Now: messageAt})
		return err
	}
	_, err := f.raw.Exec("UPDATE peer_contacts SET pairing_epoch=2 WHERE identity_key=?", f.contact)
	pairOK(t, err)
	if err := send(1); !errors.Is(err, store.ErrPairingChanged) {
		t.Fatalf("stale send: %v", err)
	}
	var rows int
	pairOK(t, f.raw.QueryRow("SELECT count(*) FROM peer_messages WHERE message_id=?", id).Scan(&rows))
	pairEqual(t, rows, 0)
	pairOK(t, send(2))
}
