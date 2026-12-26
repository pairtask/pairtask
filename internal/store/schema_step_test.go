package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// A step that fails says which one it was (#759): one name for all of them
// sent the search to the classifier, which had no part in it.
func TestAFailedSchemaStepIsNamed(t *testing.T) {
	for _, c := range []struct{ inTheWay, want string }{
		{"CREATE TABLE messages_ts (x)", "apply stats indexes: "},
		{"CREATE VIEW peer_messages_local_send AS SELECT 1", "apply request status indexes: "},
	} {
		path := filepath.Join(t.TempDir(), "broker.db")
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(c.inTheWay); err != nil {
			t.Fatal(err)
		}
		db.Close()
		s, err := Open(path)
		if err == nil {
			s.Close()
			t.Errorf("%s: opened", c.inTheWay)
			continue
		}
		if !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s: got %q, want it to start with %q", c.inTheWay, err, c.want)
		}
	}
}
