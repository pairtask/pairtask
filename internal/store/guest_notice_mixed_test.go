package store_test

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

// Two contacts can share the same workspace label and both host "worker".
// Their delivery outcomes must not be keyed by the display label.
func TestGuestNoticeMixedWorkspaces(t *testing.T) {
	for _, alias := range []string{"Other", "Studio"} {
		t.Run(alias, func(t *testing.T) {
			f := newRoomCopyFixture(t, 3)
			author, old, busy := f.contacts[0], f.contacts[1], f.contacts[2]
			setWorkspaceAlias(t, f.db, old, "Studio")
			setWorkspaceAlias(t, f.db, busy, alias)
			_, err := f.raw.Exec("UPDATE peer_contacts SET peer_version=? WHERE identity_key=?", messaging.CopySealVersion-1, old)
			pairOK(t, err)
			_, err = f.raw.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 256)
            INSERT INTO room_copies_pending(contact, pairing_epoch, message_id, room, text, to_agents, staged_at)
            SELECT identity_key, pairing_epoch, 'fill-' || i, ?, 'queued', 'worker', '2026-01-01T00:00:00Z' FROM peer_contacts, n WHERE identity_key=?`, copyRoom, busy)
			pairOK(t, err)
			pairEqual(t, f.staged(t, busy), 256)
			m := messageWire("from-guest", 1)
			m.From, m.To, m.Room = "worker", nil, copyRoom
			_, err = f.db.PeerMessages().Accept(t.Context(), author, m, messageAt)
			pairOK(t, err)
			imp := pendingGuestCopy(t, f.db)
			got, err := f.db.ImportRemote(t.Context(), imp, 1, messageAt)
			pairOK(t, err)
			pairEqual(t, got.State, store.ImportImported)
			pairEqual(t, len(got.Excluded), 2)
			var notice string
			pairOK(t, f.raw.QueryRow("SELECT text FROM room_copies_pending WHERE contact=? AND message_id LIKE 'missed-%'", author).Scan(&notice))
			t.Logf("excluded=%q, notice=%q", got.Excluded, notice)
			for _, want := range []string{"no space to queue", "too old"} {
				if !strings.Contains(notice, want) {
					t.Errorf("missing reason %q", want)
				}
			}
		})
	}
}
