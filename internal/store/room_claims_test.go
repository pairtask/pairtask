package store

import (
	"path/filepath"
	"testing"
)

func roomClaimsOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A database from before the order of guests' claims was kept gets it on
// the next start: held claims in the order they were recorded.
func TestOrderOfGuestClaimsIsAddedToAnOlderDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "older.db")
	s, err := Open(path)
	roomClaimsOK(t, err)
	_, err = s.db.Exec(`ALTER TABLE remote_claims DROP COLUMN taken;
INSERT INTO remote_claims (contact, pairing_epoch, message_id, agent, role, task, state, seq, at, received_at) VALUES
('guest', 1, 'm', 'first', 'owner', 'part', 'done', 2, 'x', 'z'), ('guest', 1, 'm', 'gone', 'owner', 'part', 'released', 2, 'x', 'y'),
('other', 1, 'm', 'second', 'owner', 'part', 'active', 1, 'x', 'y')`)
	roomClaimsOK(t, err)
	roomClaimsOK(t, s.Close())
	s, err = Open(path)
	roomClaimsOK(t, err)
	defer s.Close()
	var order string
	roomClaimsOK(t, s.db.QueryRow(`SELECT group_concat(agent, ' ') FROM (SELECT agent FROM remote_claims WHERE taken > 0 ORDER BY taken)`).Scan(&order))
	if order != "first second" {
		t.Fatalf("held in the order %q, want first, then second, and none for a released claim", order)
	}
}
