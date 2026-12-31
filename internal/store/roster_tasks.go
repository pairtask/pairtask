package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/pairbook"
)

// Roster grants are distinct from manual marks. A membership interruption
// ends the grant, even if a later roster binds both machines again.
const rosterTasksSchema = `
CREATE TABLE IF NOT EXISTS roster_tasks (
 contact TEXT NOT NULL, pairing_epoch INTEGER NOT NULL, key_id TEXT NOT NULL,
 space TEXT NOT NULL, person TEXT NOT NULL, own TEXT NOT NULL,
 expires INTEGER NOT NULL, since TEXT NOT NULL,
 PRIMARY KEY(contact,key_id)
);
`

type rosterLink struct {
	space, person, own string
	expires            int64
}

// Read the signed map, its pin and rollback mark in the same snapshot
// as the decision. An expired or suspended map never identifies a person.
func rosterFor(ctx context.Context, tx *sql.Tx, contact, requiredSpace string) (rosterLink, error) {
	own, known, err := ownIdentity(ctx, tx)
	if err != nil || !known {
		return rosterLink{}, err
	}
	var link rosterLink
	err = eachRoster(ctx, tx, requiredSpace, func(v pairbook.VerifiedMap) bool {
		p, ok := v.BoundTo(own)
		if !ok || !slices.Contains(p.Workspaces, contact) {
			return false
		}
		link = rosterLink{v.Space, p.Selector(), own, v.ExpiresAt}
		return true
	})
	return link, err
}

// eachRoster gives found the map in force of space, or of every pinned
// space for "", until it answers true: each verified against the pin and
// the mark, neither expired nor suspended, and read only when its turn
// comes.
func eachRoster(ctx context.Context, tx *sql.Tx, space string, found func(pairbook.VerifiedMap) bool) error {
	rows, err := tx.QueryContext(ctx, `SELECT p.space,p.owner,m.map,m.version,m.digest
 FROM space_pins p JOIN space_maps m USING(space)
 LEFT JOIN space_map_suspensions s USING(space) WHERE s.space IS NULL AND (?1='' OR p.space=?1) ORDER BY p.space`, space)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		v, err := verifiedRoster(rows)
		if err != nil {
			return err
		}
		if found(v) {
			return nil
		}
	}
	return rows.Err()
}

func verifiedRoster(rows *sql.Rows) (pairbook.VerifiedMap, error) {
	var space, owner, version string
	var body, digest []byte
	if err := rows.Scan(&space, &owner, &body, &version, &digest); err != nil {
		return pairbook.VerifiedMap{}, err
	}
	m, mark, ok, err := decodeSpaceMap(body, version, digest)
	if err != nil || !ok {
		return pairbook.VerifiedMap{}, nil
	}
	v, err := m.Verify(space, owner, mark, time.Now())
	if err != nil {
		return pairbook.VerifiedMap{}, nil
	}
	return v, nil
}

func (l rosterLink) enable(ctx context.Context, tx *sql.Tx, m protocol.Message) error {
	now := time.Now()
	if l.space == "" || now.UnixMilli() >= l.expires {
		return ErrPersonKeyChanged
	}
	if err := forgetRosterTasks(ctx, tx, m); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO roster_tasks(contact,pairing_epoch,key_id,space,person,own,expires,since)
 VALUES (?,?,?,?,?,?,?,?)`, m.ContactKey, m.ContactEpoch, m.ContactText, l.space, l.person, l.own, l.expires, msgStamp(now))
	return err
}

func forgetRosterTasks(ctx context.Context, tx *sql.Tx, m protocol.Message) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM roster_tasks WHERE contact=? AND key_id=?", m.ContactKey, m.ContactText)
	return err
}

// Refresh only uninterrupted grants. Compare the stable person selector
// and both workspace keys, never names or addresses.
func renewRosterTasks(ctx context.Context, tx *sql.Tx, v pairbook.VerifiedMap, now time.Time) error {
	own, _, err := ownIdentity(ctx, tx)
	if err != nil {
		return err
	}
	me, _ := v.BoundTo(own)
	machines, err := json.Marshal(me.Workspaces)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM roster_tasks WHERE space=? AND
 (own<>? OR person<>? OR NOT EXISTS (SELECT 1 FROM json_each(?) WHERE value=contact))`,
		v.Space, own, me.Selector(), string(machines))
	if err != nil {
		return err
	}
	// A lapse pauses the switch. Reset the lower time bound so no
	// message signed or staged during the gap acquires authority on replay.
	_, err = tx.ExecContext(ctx, `UPDATE roster_tasks SET expires=?,
 since=CASE WHEN expires<=? THEN ? ELSE since END WHERE space=?`, v.ExpiresAt, now.UnixMilli(), msgStamp(now), v.Space)
	return err
}

// PausedTasks are the contacts whose permission for tasks waits for a
// current member list, and since when: the first expiry that still counts
// for the current pairing, under a key accepted here.
func (s *Store) PausedTasks(ctx context.Context, now time.Time) (map[string]time.Time, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT g.contact, MIN(g.expires) FROM roster_tasks g
 JOIN peer_contacts c ON c.identity_key=g.contact AND c.pairing_epoch=g.pairing_epoch AND c.unpaired_at=''
 JOIN `+contactPins+` r ON r.key_id=g.key_id AND r.workspace=g.contact AND r.person=1 AND r.approved=1
 WHERE g.expires<=? GROUP BY g.contact`, now.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var contact string
		var since int64
		if err := rows.Scan(&contact, &since); err != nil {
			return nil, err
		}
		out[contact] = time.UnixMilli(since).UTC()
	}
	return out, rows.Err()
}

func rosterOptIn(op string) bool {
	return op == protocol.ContactOpAllowTasks || op == protocol.ContactOpAllowPairbookTasks
}

func (l rosterLink) trustAndEnable(ctx context.Context, tx *sql.Tx, m protocol.Message) error {
	if m.ContactOp == protocol.ContactOpAllowPairbookTasks {
		if err := pinContactPerson(ctx, tx, personPin{m.ContactKey, m.ContactText}, time.Now()); err != nil {
			return err
		}
	}
	return l.enable(ctx, tx, m)
}
