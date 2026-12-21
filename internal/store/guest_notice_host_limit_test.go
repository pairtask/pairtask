package store_test

import (
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
	"strings"
	"testing"
)

func TestGuestNoticeHostLimitWithEmptyDestination(t *testing.T) {
	f := newRoomCopyFixture(t, 2)
	author, dest := f.contacts[0], f.contacts[1]
	setWorkspaceAlias(t, f.db, dest, "Healthy")
	// Sixteen unrelated queues leave 4096 bytes overall, enough for a notice.
	for i := 0; i < 16; i++ {
		other := messageContact(t, f.db, 3+i)
		bytesLast := messaging.TextBytes
		if i == 15 {
			bytesLast -= 4096
		}
		_, err := f.raw.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 64)
         INSERT INTO room_copies_pending(contact, pairing_epoch, message_id, room, text, to_agents, staged_at)
         SELECT identity_key, pairing_epoch, 'fill-' || i, 'unrelated', CASE WHEN i=64 THEN ? ELSE ? END, 'worker', '2026-01-01T00:00:00Z' FROM peer_contacts, n WHERE identity_key=?`,
			strings.Repeat("x", bytesLast), strings.Repeat("x", messaging.TextBytes), other)
		pairOK(t, err)
	}
	pairEqual(t, f.count(t, "SELECT SUM(length(CAST(text AS BLOB))) FROM room_copies_pending"), (16<<20)-4096)
	pairEqual(t, f.staged(t, dest), 0)
	pairEqual(t, f.queued(t, dest), 0)
	m := messageWire("from-guest", 1)
	m.From, m.To, m.Room, m.Text = "worker", nil, copyRoom, strings.Repeat("y", 8192)
	_, err := f.db.PeerMessages().Accept(t.Context(), author, m, messageAt)
	pairOK(t, err)
	imp := pendingGuestCopy(t, f.db)
	got, err := f.db.ImportRemote(t.Context(), imp, 1, messageAt)
	pairOK(t, err)
	pairEqual(t, got.State, store.ImportImported)
	pairEqual(t, len(got.Excluded), 1)
	pairEqual(t, got.Excluded[0], "worker@Healthy")
	var notice string
	pairOK(t, f.raw.QueryRow("SELECT text FROM room_copies_pending WHERE contact=? AND message_id LIKE 'missed-%'", author).Scan(&notice))
	t.Logf("destination staged=%d, queued=%d, host had 4096 bytes left for an 8192-byte post. %s", f.staged(t, dest), f.queued(t, dest), notice)
	if strings.Contains(notice, "waiting for their workspace") || strings.Contains(notice, "once its link catches up") {
		t.Error("a full host queue was attributed to an empty destination queue")
	}
}
