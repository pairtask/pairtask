package hub

import (
	"bytes"
	"database/sql"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

func TestSealNoticeBacklogAcceptanceBrokerSignsOnce(t *testing.T) {
	ctx := t.Context()
	path := t.TempDir() + "/notice.db"
	db, err := store.Open(path)
	messageWorkerOK(t, err)
	t.Cleanup(func() { db.Close() })
	h := New(db, 0, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if problem := h.loadIdentity(ctx); problem != "" {
		t.Fatal(problem)
	}
	contact := remoteHubContact(t, h, 1)
	now := time.Now()
	_, err = db.PeerMessages().Queue(ctx, messaging.Outgoing{Contact: contact, ID: "old-notice", Text: protocol.SigningNoticeMarker, Now: now})
	messageWorkerOK(t, err)
	// A released database may contain a broker notice with no seal. Only
	// the migration fixture may set the reserved sender directly.
	raw, err := sql.Open("sqlite", path)
	messageWorkerOK(t, err)
	defer raw.Close()
	_, err = raw.Exec("UPDATE peer_messages SET from_agent=? WHERE message_id='old-notice'", messaging.SystemSender)
	messageWorkerOK(t, err)
	var kept []byte
	for range 2 {
		bound, err := h.admit(ctx, contact)
		messageWorkerOK(t, err)
		limit := messaging.SessionLimit
		limit.Version = messaging.SealVersion
		rows, err := bound.Offer(ctx, contact, now, limit)
		messageWorkerOK(t, err)
		messageSyncEqual(t, len(rows), 1)
		assertWorkspaceAgentSeal(t, rows[0], agentSealContext{messaging.SystemSender, contact, h.identity.Fingerprint()})
		if kept != nil && !bytes.Equal(kept, rows[0].Seal) {
			t.Fatal("notice was signed again on retry")
		}
		kept = bytes.Clone(rows[0].Seal)
	}
}
