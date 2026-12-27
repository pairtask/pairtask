package store

import (
	"context"
	"database/sql"
	"maps"
)

// Central machine names (Siamion, 2026-12-10): what a space's Pairbook
// calls each of its machines, set there by an admin or the machine's
// owner. The Pairbook's word, kept by space and only displayed: routing
// and authorization stay on keys.
const givenNamesSchema = `
CREATE TABLE IF NOT EXISTS space_given_names (
    space     TEXT NOT NULL,
    workspace TEXT NOT NULL,
    name      TEXT NOT NULL,
    PRIMARY KEY (space, workspace)
);
`

// GivenNames are central names, by space and then machine.
type GivenNames map[string]map[string]string

// KeepGivenNames keeps a pinned space's central names as its Pairbook just
// listed them: one for each machine in names, "" for a machine listed
// without one. A machine it doesn't mention keeps its name, unless shown,
// the machines of the space's current map, leaves it out.
func (s *Store) KeepGivenNames(ctx context.Context, space string, names map[string]string, shown map[string]bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	kept, err := givenNamesOf(ctx, tx, space)
	if err != nil {
		return err
	}
	for workspace, name := range givenChanges(kept, names, shown) {
		if err := keepGivenName(ctx, tx, givenName{space, workspace, name}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// givenChanges are names, and "" for each machine kept a name that shown
// leaves out.
func givenChanges(kept, names map[string]string, shown map[string]bool) map[string]string {
	out := map[string]string{}
	maps.Copy(out, names)
	for workspace := range kept {
		if !shown[workspace] {
			out[workspace] = ""
		}
	}
	return out
}

type givenName struct{ space, workspace, name string }

func keepGivenName(ctx context.Context, tx *sql.Tx, g givenName) error {
	if g.name == "" {
		_, err := tx.ExecContext(ctx, `DELETE FROM space_given_names WHERE space = ? AND workspace = ?`, g.space, g.workspace)
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO space_given_names (space, workspace, name)
SELECT ?1, ?2, ?3 WHERE EXISTS (SELECT 1 FROM space_pins WHERE space = ?1)
ON CONFLICT (space, workspace) DO UPDATE SET name = excluded.name`, g.space, g.workspace, g.name)
	return err
}

// Calls: a pinned space's Pairbook calls the machine by name.
func (g GivenNames) Calls(workspace, name string) bool {
	for _, names := range g {
		if names[workspace] == name && name != "" {
			return true
		}
	}
	return false
}

// GivenNames is every pinned space's central names.
func (s *Store) GivenNames(ctx context.Context) (GivenNames, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT space, workspace, name FROM space_given_names`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := GivenNames{}
	for rows.Next() {
		var g givenName
		if err := rows.Scan(&g.space, &g.workspace, &g.name); err != nil {
			return nil, err
		}
		if out[g.space] == nil {
			out[g.space] = map[string]string{}
		}
		out[g.space][g.workspace] = g.name
	}
	return out, rows.Err()
}

func givenNamesOf(ctx context.Context, tx *sql.Tx, space string) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT workspace, name FROM space_given_names WHERE space = ?`, space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var workspace, name string
		if err := rows.Scan(&workspace, &name); err != nil {
			return nil, err
		}
		out[workspace] = name
	}
	return out, rows.Err()
}
