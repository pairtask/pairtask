package store

import (
	"path/filepath"
	"testing"
)

// A database from before the order of guests' claims was kept gets it on
// the next start: held claims in the order they were recorded.
func TestOrderOfGuestClaimsIsAddedToAnOlderDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "older.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`ALTER TABLE remote_claims DROP COLUMN taken`,
		`INSERT INTO remote_claims (contact, pairing_epoch, message_id, agent, role, task, state, seq, at, received_at) VALUES
('guest', 1, 'm', 'first', 'owner', 'part', 'done', 2, 'x', 'z'), ('guest', 1, 'm', 'gone', 'owner', 'part', 'released', 2, 'x', 'y'),
('other', 1, 'm', 'second', 'owner', 'part', 'active', 1, 'x', 'y')`,
	} {
		if _, err := s.db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var first, second, gone int
	if err := s.db.QueryRow(`SELECT SUM(taken) FILTER (WHERE agent = 'first'), SUM(taken) FILTER (WHERE agent = 'second'), SUM(taken) FILTER (WHERE agent = 'gone') FROM remote_claims`).
		Scan(&first, &second, &gone); err != nil {
		t.Fatal(err)
	}
	if gone != 0 || first == 0 {
		t.Fatalf("first %d, released %d, want a place and none", first, gone)
	}
	if second <= first {
		t.Fatalf("second took its slot at %d, before the first at %d", second, first)
	}
}
