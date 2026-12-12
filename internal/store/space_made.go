package store

import (
	"context"
	"strings"

	"github.com/pairtask/pairtask/internal/peer"
)

// SpaceMadeBy is the space whose connection made each contact's current
// epoch, ended or not (#612): its pairing operation names it, as
// "space:" + space + ":" + connect ID. A later pairing by hand or code
// replaces the operation, and with it the space.
func (s *Store) SpaceMadeBy(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT identity_key, pairing_op FROM peer_contacts WHERE pairing_op LIKE ? || '%'`, peer.SpaceOperationPrefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var key, op string
		if err := rows.Scan(&key, &op); err != nil {
			return nil, err
		}
		if space, _, ok := strings.Cut(strings.TrimPrefix(op, peer.SpaceOperationPrefix), ":"); ok && space != "" {
			out[key] = space
		}
	}
	return out, rows.Err()
}
