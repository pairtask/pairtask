package store

import (
	"context"
	"time"
)

// spaceLabelsSchema keeps each pinned space's last label (#515), so a
// caption survives the Pairbook being unreachable.
const spaceLabelsSchema = `
CREATE TABLE IF NOT EXISTS space_labels (
    space TEXT PRIMARY KEY,
    label TEXT NOT NULL,
    at    TEXT NOT NULL
);
`

// KeepSpaceLabel keeps label as id's, for a pinned space only; an empty
// label keeps the one before. It reports whether the label changed.
func (s *Store) KeepSpaceLabel(ctx context.Context, id, label string, at time.Time) (bool, error) {
	if label == "" {
		return false, nil
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO space_labels (space, label, at) SELECT ?, ?, ? WHERE EXISTS (SELECT 1 FROM space_pins WHERE space = ?)
ON CONFLICT (space) DO UPDATE SET label = excluded.label, at = excluded.at WHERE label != excluded.label`, id, label, stamp(at), id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// SpaceLabels is each pinned space's kept label.
func (s *Store) SpaceLabels(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT l.space, l.label FROM space_labels l JOIN space_pins p ON p.space = l.space`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, label string
		if err := rows.Scan(&id, &label); err != nil {
			return nil, err
		}
		out[id] = label
	}
	return out, rows.Err()
}
