package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// A space's hold on a contact (#608; Siamion, 2026-12-12: a laptop that
// can't reach its Pairbook pauses, never unpairs). While its spaces' maps
// have lapsed and no current one grants a space-made contact, no session
// is admitted with it and a live one is fenced, as for the operator's
// pause; unlike it, chat still queues, and the hold ends by itself. Each
// change moves the generation on and tells the peer, which sees it as
// paused, then resumed, over the notices it already knows (codex-1,
// 2026-12-12). The operator's own pause wins: while it stands, a hold
// tells the peer nothing, and a resume during a hold tells it nothing
// either, the link still held.

// ErrSpaceHeld is a contact its spaces hold while their Pairbook can't be
// reached: it resumes once a current map grants it.
var ErrSpaceHeld = errors.New("held by its spaces until their Pairbook answers")

// SetSpaceHold starts (held) or ends a space's hold on a contact, at.
// changed is false when it already stood so, or the contact is unpaired or
// unknown, which nothing then changes.
func (s *Store) SetSpaceHold(ctx context.Context, contact string, held bool, at time.Time) (changed bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	changed, err = holdIn(ctx, tx, holdChange{contact, held, at})
	if err != nil || !changed {
		return false, err
	}
	return true, tx.Commit()
}

// holdChange is a hold starting (held) or ending on a contact, at.
type holdChange struct {
	contact string
	held    bool
	at      time.Time
}

// holdIn is SetSpaceHold inside its transaction.
func holdIn(ctx context.Context, tx *sql.Tx, c holdChange) (bool, error) {
	contact, held := c.contact, c.held
	var heldSince, pausedAt, unpairedAt string
	var generation int64
	err := tx.QueryRowContext(ctx, `SELECT space_held_since, paused_at, unpaired_at, generation FROM peer_contacts WHERE identity_key = ?`, contact).
		Scan(&heldSince, &pausedAt, &unpairedAt, &generation)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	case err != nil:
		return false, err
	case unpairedAt != "", (heldSince != "") == held:
		return false, nil
	case held && !managedNowIn(ctx, tx, contact):
		return false, nil // a direct pairing replaced the space's: no space holds it
	case uint64(generation) >= maxStoredGen:
		return false, errGenerationExhausted
	}
	if _, err := tx.ExecContext(ctx, `UPDATE peer_contacts SET space_held_since = ?, generation = ? WHERE identity_key = ?`,
		holdStamp(held, c.at), generation+1, contact); err != nil {
		return false, err
	}
	if pausedAt != "" {
		return true, nil // the operator's pause stands: the peer already sees paused
	}
	return true, queueChangeNotice(ctx, tx, contact, pauseNotice(held))
}

// managedNowIn: a space made the contact's current epoch and still
// manages it, read in the hold's own transaction.
func managedNowIn(ctx context.Context, tx *sql.Tx, contact string) bool {
	var managed bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM space_contacts s JOIN peer_contacts c
ON c.identity_key = s.workspace AND c.pairing_epoch = s.epoch WHERE s.workspace = ? AND c.unpaired_at = '')`, contact).Scan(&managed)
	return err == nil && managed
}

var errGenerationExhausted = errors.New("the contact's generation is exhausted")

func holdStamp(held bool, at time.Time) string {
	if !held {
		return ""
	}
	return msgStamp(at)
}

// queuePauseNotice queues the notice of the operator's pause or resume,
// but no resume while its spaces still hold the contact: the peer would be
// told it can send while nothing is admitted.
func queuePauseNotice(ctx context.Context, tx *sql.Tx, r ContactPause) error {
	if !r.Paused {
		var heldSince string
		if err := tx.QueryRowContext(ctx, `SELECT space_held_since FROM peer_contacts WHERE identity_key = ?`, r.Contact).Scan(&heldSince); err != nil {
			return err
		}
		if heldSince != "" {
			return nil
		}
	}
	return queueChangeNotice(ctx, tx, r.Contact, pauseNotice(r.Paused))
}
