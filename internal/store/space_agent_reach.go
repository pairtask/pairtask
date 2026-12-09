package store

import (
	"context"
	"database/sql"
	"errors"
)

// AgentReachSnapshot is what this machine knows about a contact's current
// pairing and the directory it last received. An empty known directory is
// distinct from a directory that has not arrived. Neither is a grant.
type AgentReachSnapshot struct {
	Connected      bool
	DirectoryKnown bool
	Agents         []string
}

// SpaceAgentReach reads the present pairing and its directory in a single
// transaction, so retirement or a new epoch cannot make an old directory
// look current. It does not change any grant or contact.
func (s *Store) SpaceAgentReach(ctx context.Context, workspaces []string) (map[string]AgentReachSnapshot, error) {
	out := make(map[string]AgentReachSnapshot, len(workspaces))
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		for _, key := range workspaces {
			reach, err := readAgentReach(ctx, tx, key)
			if err != nil {
				return err
			}
			out[key] = reach
		}
		return nil
	})
	return out, err
}

func readAgentReach(ctx context.Context, tx *sql.Tx, key string) (AgentReachSnapshot, error) {
	var seen sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT c.directory_at FROM peer_contacts c
WHERE c.identity_key = ?1 AND c.unpaired_at = '' AND c.paused_at = ''
  AND c.peer_state NOT IN ('paused', 'unpaired') AND `+pairingConfirmed, key).Scan(&seen)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentReachSnapshot{}, nil
	}
	if err != nil {
		return AgentReachSnapshot{}, err
	}
	reach := AgentReachSnapshot{Connected: true, DirectoryKnown: seen.Valid && seen.String != ""}
	if reach.DirectoryKnown {
		reach.Agents, err = storedDirectory(ctx, tx, key)
	}
	return reach, err
}
