package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/pairtask/pairtask/pairbook"
)

// Shares that come back (#638). A team space can end a pairing it made and
// make it again with nobody asking. What this side shared over it then
// comes back in the install's own transaction, but only over a pairing
// made for the same workspace key and the same person, right after one a
// space ended. The operator's own steps prevent it: an unshared agent's
// grant is gone, an unpair or a block of that pairing is in the ledger of
// operations, a pairing by code or link takes the epoch between, and a
// space left and joined again has another pin. Each is read from its own
// record as the shares would come back, so it counts whatever version
// wrote it. Only agent shares come back; keys accepted, tasks allowed,
// review permissions and rooms start over.

// spacePeopleSchema keeps whose machine a space-made pairing was with, as
// the space's verified map said, under which pin of the space, and whether
// a space ended that pairing. The person is the map's index: stable across
// a person's key changes, and an org person's own to one space.
const spacePeopleSchema = `
CREATE TABLE IF NOT EXISTS space_pairing_people (
    contact        TEXT PRIMARY KEY,
    epoch          INTEGER NOT NULL,
    space          TEXT NOT NULL,
    joined_at      TEXT NOT NULL,
    person         TEXT NOT NULL,
    ended_by_space INTEGER NOT NULL DEFAULT 0
);
`

// spacePairing is one space-made pairing and the person behind it, "" when
// no verified map says.
type spacePairing struct {
	contact       string
	epoch         int64
	space, person string
}

// personIn is who space's current map binds contact to, "" when it can't
// be told.
func personIn(ctx context.Context, tx *sql.Tx, space, contact string) (string, error) {
	if space == "" {
		return "", nil // never any space's word for it
	}
	var person string
	err := eachRoster(ctx, tx, space, func(v pairbook.VerifiedMap) bool {
		p, ok := v.BoundTo(contact)
		if ok {
			person = pairbook.LineageHex(p.Lineage)
		}
		return ok
	})
	return person, err
}

// restoreShares shares again what the pairing before p shared, when a space
// ended that one and it was with the same person, and records p's person
// for the next time. It answers how many agents are shared again.
func restoreShares(ctx context.Context, tx *sql.Tx, p spacePairing, at time.Time) (int, error) {
	same, err := endedWithSamePerson(ctx, tx, p)
	if err != nil {
		return 0, err
	}
	if err := keepSpacePerson(ctx, tx, p); err != nil || !same {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO peer_grants (contact, pairing_epoch, agent, granted_at)
SELECT contact, ?2, agent, ?3 FROM peer_grants
WHERE contact = ?1 AND pairing_epoch = ?2 - 1 AND agent IN (SELECT agent_id FROM durable_agents)
ON CONFLICT DO NOTHING`, p.contact, p.epoch, msgStamp(at))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// endedWithSamePerson: a space ended the pairing right before p, it was
// with p's person, this workspace has been in that space since, and the
// operator neither unpaired nor blocked it, not even once it had ended.
func endedWithSamePerson(ctx context.Context, tx *sql.Tx, p spacePairing) (bool, error) {
	var person string
	err := tx.QueryRowContext(ctx, `SELECT p.person FROM space_pairing_people p
JOIN space_pins s ON s.space = p.space AND s.joined_at = p.joined_at
WHERE p.contact = ? AND p.epoch = ? AND p.ended_by_space = 1
  AND NOT EXISTS (SELECT 1 FROM contact_unpair_results r JOIN operator_contact_requests o ON o.operation_id = r.operation_id
    WHERE o.contact = p.contact AND r.pairing_epoch = p.epoch)`,
		p.contact, p.epoch-1).Scan(&person)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && person == p.person, err
}

// keepSpacePerson records p's person as p is made, the only time the map is
// known to name who it is made with: the machine can belong to someone else
// later. A pairing made before this was kept stays without one, and what
// was shared over it doesn't come back.
func keepSpacePerson(ctx context.Context, tx *sql.Tx, p spacePairing) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM space_pairing_people WHERE contact = ?`, p.contact); err != nil || p.person == "" {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO space_pairing_people (contact, epoch, space, joined_at, person)
SELECT ?1, ?2, space, joined_at, ?4 FROM space_pins WHERE space = ?3`, p.contact, p.epoch, p.space, p.person)
	return err
}

// markSpaceEnded records that a space, not the operator, ended contact's
// pairing at epoch.
func markSpaceEnded(ctx context.Context, tx *sql.Tx, contact string, epoch int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE space_pairing_people SET ended_by_space = 1 WHERE contact = ? AND epoch = ?`, contact, epoch)
	return err
}
