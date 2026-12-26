package store

import (
	"context"
	"time"
)

// A pairing made again (#638). Everything shared lives with one pairing:
// when two workspaces are paired anew by hand, or by a team space for
// another person, the new pairing starts with nothing shared. A pairing a
// space ended and made again for the same machine and person shares the
// same agents again (space_share_restore.go). What this keeps in view is
// that it happened, when, and what this side shared before and doesn't
// now, so the operator can share it again on purpose.

// RemadePairing is a contact's current pairing when it is not its first.
type RemadePairing struct {
	// MadeAt is when the current pairing was installed; zero when no
	// record of it is kept.
	MadeAt time.Time
	// SharedBefore are the agents this side shared under the pairing
	// before this one that it doesn't share now, and still has.
	SharedBefore []string
}

// RemadePairings is every paired contact whose pairing was made again, by
// its key.
func (s *Store) RemadePairings(ctx context.Context) (map[string]RemadePairing, error) {
	contacts, err := queryStrings(ctx, s.db, `SELECT identity_key FROM peer_contacts WHERE pairing_epoch > 1 AND unpaired_at = '' ORDER BY identity_key`)
	if err != nil {
		return nil, err
	}
	out := make(map[string]RemadePairing, len(contacts))
	for _, c := range contacts {
		r, err := s.remadePairing(ctx, c)
		if err != nil {
			return nil, err
		}
		out[c] = r
	}
	return out, nil
}

func (s *Store) remadePairing(ctx context.Context, contact string) (RemadePairing, error) {
	var r RemadePairing
	var made string
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT x.installed_at FROM pairing_exchanges x
WHERE x.identity_key = ?1 AND x.installed_epoch = `+currentEpochOf1+` AND x.installed_at IS NOT NULL
ORDER BY x.installed_at DESC LIMIT 1), '')`, contact).Scan(&made)
	if err != nil {
		return r, err
	}
	if made != "" {
		if r.MadeAt, err = time.Parse(time.RFC3339Nano, made); err != nil {
			return r, err
		}
	}
	r.SharedBefore, err = queryStrings(ctx, s.db, sharedBeforeQuery, contact)
	return r, err
}

// sharedBeforeQuery: the agents granted to contact ?1 under the newest
// earlier pairing that granted any, less those granted now and those this
// workspace no longer has.
const sharedBeforeQuery = `SELECT g.agent FROM peer_grants g
WHERE g.contact = ?1
  AND g.pairing_epoch = (SELECT MAX(p.pairing_epoch) FROM peer_grants p WHERE p.contact = ?1 AND p.pairing_epoch < ` + currentEpochOf1 + `)
  AND g.agent NOT IN (SELECT n.agent FROM peer_grants n WHERE n.contact = ?1 AND n.pairing_epoch = ` + currentEpochOf1 + `)
  AND g.agent IN (SELECT agent_id FROM durable_agents)
ORDER BY g.agent`
