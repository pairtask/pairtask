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
// space ended. The operator's own steps end that: an unshared agent's
// grant is gone, and an unpair, a block, a pairing by code or link, and
// leaving the space forget the row here. Only agent shares come back; keys
// accepted, tasks allowed, review permissions and rooms start over.

// spacePeopleSchema keeps whose machine a space-made pairing was with, as
// the space's verified map said, and whether a space ended that pairing.
// The person is the map's index: stable across a person's key changes, and
// an org person's own to one space.
const spacePeopleSchema = `
CREATE TABLE IF NOT EXISTS space_pairing_people (
    contact        TEXT PRIMARY KEY,
    epoch          INTEGER NOT NULL,
    space          TEXT NOT NULL,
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
	maps, err := currentRosters(ctx, tx, space)
	if err != nil {
		return "", err
	}
	for _, v := range maps {
		if person := boundPerson(v, contact); person != "" {
			return person, nil
		}
	}
	return "", nil
}

func boundPerson(v pairbook.VerifiedMap, contact string) string {
	p, ok := v.BoundTo(contact)
	if !ok {
		return ""
	}
	return pairbook.LineageHex(p.Lineage)
}

// restoreShares shares again what the pairing before p shared, when a space
// ended that one and it was with the same person, and records p's person
// for the next time. It answers how many agents are shared again.
func restoreShares(ctx context.Context, tx *sql.Tx, p spacePairing, at time.Time) (int, error) {
	same, err := endedWithSamePerson(ctx, tx, p)
	if err != nil {
		return 0, err
	}
	if err := forgetSpacePerson(ctx, tx, p.contact); err != nil {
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

// endedWithSamePerson: a space ended the pairing right before p, and it was
// with p's person.
func endedWithSamePerson(ctx context.Context, tx *sql.Tx, p spacePairing) (bool, error) {
	var person string
	err := tx.QueryRowContext(ctx, `SELECT person FROM space_pairing_people WHERE contact = ? AND epoch = ? AND ended_by_space = 1`,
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
	if p.person == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO space_pairing_people (contact, epoch, space, person) VALUES (?, ?, ?, ?)`,
		p.contact, p.epoch, p.space, p.person)
	return err
}

// markSpaceEnded records that a space, not the operator, ended contact's
// pairing at epoch.
func markSpaceEnded(ctx context.Context, tx *sql.Tx, contact string, epoch int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE space_pairing_people SET ended_by_space = 1 WHERE contact = ? AND epoch = ?`, contact, epoch)
	return err
}

// forgetSpacePerson: nothing shared with contact before comes back.
func forgetSpacePerson(ctx context.Context, tx *sql.Tx, contact string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM space_pairing_people WHERE contact = ?`, contact)
	return err
}
