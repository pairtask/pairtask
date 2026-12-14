package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
)

// Space maps (Pairbook v1): the last owner-signed map this workspace
// verified for each pinned space, and its mark (version and digest). The
// mark only goes up, survives restarts and outlives the map's expiry: it is
// what refuses an older or different map, and the owner renews from the
// last map. A map is written only after it verifies against the space's
// pin and the stored mark, and only if that mark is still the stored one
// (compare and swap), so two writers through separate handles can't both
// win.

const spaceMapsSchema = rosterTasksSchema + `
CREATE TABLE IF NOT EXISTS space_maps (
    space   TEXT PRIMARY KEY,
    map     BLOB NOT NULL,
    version TEXT NOT NULL,
    digest  BLOB NOT NULL,
    kept_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS space_map_suspensions (
    space TEXT PRIMARY KEY
);
`

// ErrNoSpacePin: a map for a space this workspace hasn't pinned.
var ErrNoSpacePin = errors.New("store: no pin for this space")

// storedMark is a space's stored mark; found is false when none is stored.
type storedMark struct {
	pairbook.Mark
	found bool
}

// KeepSpaceMap verifies m as space's map at now, against the pinned owner
// and the stored mark, and stores it when it is newer. The same map again
// changes nothing. On any error nothing is stored.
func (s *Store) KeepSpaceMap(ctx context.Context, space string, m pairbook.SignedSpaceMap, now time.Time) (pairbook.VerifiedMap, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return pairbook.VerifiedMap{}, err
	}
	defer tx.Rollback()
	v, err := keepSpaceMap(ctx, tx, mapWrite{space, m, now})
	if err != nil {
		return pairbook.VerifiedMap{}, err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM space_map_suspensions WHERE space = ?", space); err != nil {
		return pairbook.VerifiedMap{}, err
	}
	if err := renewRosterTasks(ctx, tx, v, now); err != nil {
		return pairbook.VerifiedMap{}, err
	}
	return v, tx.Commit()
}

// SuspendSpaceMap records an authoritative directory refusal without
// discarding the signed map or its anti-rollback mark. Do not apply a
// response for a replaced pin or a map that moved while the request ran.
func (s *Store) SuspendSpaceMap(ctx context.Context, pin space.Pin, mark pairbook.Mark) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	current, err := suspensionCurrent(ctx, tx, pin, mark)
	if err != nil || !current {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO space_map_suspensions (space) VALUES (?) ON CONFLICT DO NOTHING", pin.Space); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM roster_tasks WHERE space=?", pin.Space); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func suspensionCurrent(ctx context.Context, tx *sql.Tx, pin space.Pin, mark pairbook.Mark) (bool, error) {
	held, found, err := spacePin(ctx, tx, pin.Space)
	if err != nil || !found {
		return false, err
	}
	if !held.Equal(pin) {
		return false, nil
	}
	current, err := spaceMark(ctx, tx, pin.Space)
	return current.Mark == mark, err
}

// SpaceMapSuspended reports a directory refusal that has not been cleared
// by a successful verified map read or publication.
func (s *Store) SpaceMapSuspended(ctx context.Context, id string) (bool, error) {
	var suspended bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM space_map_suspensions WHERE space=?)", id).Scan(&suspended)
	return suspended, err
}

// mapWrite is a map to keep: its expected space, the map, and when.
type mapWrite struct {
	space string
	m     pairbook.SignedSpaceMap
	now   time.Time
}

func keepSpaceMap(ctx context.Context, tx *sql.Tx, w mapWrite) (pairbook.VerifiedMap, error) {
	pin, ok, err := spacePin(ctx, tx, w.space)
	if err != nil {
		return pairbook.VerifiedMap{}, err
	}
	if !ok {
		return pairbook.VerifiedMap{}, ErrNoSpacePin
	}
	prev, err := spaceMark(ctx, tx, w.space)
	if err != nil {
		return pairbook.VerifiedMap{}, err
	}
	v, err := w.m.Verify(w.space, pin.Owner, prev.Mark, w.now)
	if err != nil || v.Mark == prev.Mark {
		return v, err
	}
	return v, swapSpaceMap(ctx, tx, w, prev)
}

// swapSpaceMap writes m in place of the map prev names, only if prev is
// still what is stored.
func swapSpaceMap(ctx context.Context, tx *sql.Tx, w mapWrite, prev storedMark) error {
	m := w.m
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	mark := m.SpaceMap.Mark()
	res, err := tx.ExecContext(ctx, `INSERT INTO space_maps (space, map, version, digest, kept_at) VALUES (?1, ?2, ?3, ?4, ?5)
ON CONFLICT (space) DO UPDATE SET map = ?2, version = ?3, digest = ?4, kept_at = ?5
WHERE space_maps.version = ?6 AND space_maps.digest = ?7`,
		m.Space, body, strconv.FormatUint(mark.Version, 10), mark.Digest[:], msgStamp(w.now), strconv.FormatUint(prev.Version, 10), prev.Digest[:])
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.Join(pairbook.ErrRollback, err) // another writer moved the mark first
	}
	return nil
}

// SpaceMapMark returns the last durable mark, zero before a map is kept.
func (s *Store) SpaceMapMark(ctx context.Context, id string) (pairbook.Mark, error) {
	mark, err := spaceMark(ctx, s.db, id)
	return mark.Mark, err
}

// spaceMark is space's stored mark.
func spaceMark(ctx context.Context, q rowQuerier, space string) (storedMark, error) {
	var version string
	var digest []byte
	err := q.QueryRowContext(ctx, `SELECT version, digest FROM space_maps WHERE space = ?`, space).Scan(&version, &digest)
	if errors.Is(err, sql.ErrNoRows) {
		return storedMark{}, nil
	}
	if err != nil {
		return storedMark{}, err
	}
	return parseMark(version, digest)
}

func parseMark(version string, digest []byte) (storedMark, error) {
	v, err := strconv.ParseUint(version, 10, 64)
	if err != nil || len(digest) != 32 {
		return storedMark{}, errors.New("store: damaged space map mark")
	}
	m := storedMark{found: true}
	m.Version = v
	copy(m.Digest[:], digest)
	return m, nil
}

// SpaceMap is space's last kept map and its mark, even if expired; found is
// false when none is kept. A stored map that no longer matches its mark is
// an error, never returned.
func (s *Store) SpaceMap(ctx context.Context, space string) (pairbook.SignedSpaceMap, pairbook.Mark, bool, error) {
	var body, digest []byte
	var version string
	err := s.db.QueryRowContext(ctx, `SELECT map, version, digest FROM space_maps WHERE space = ?`, space).Scan(&body, &version, &digest)
	if errors.Is(err, sql.ErrNoRows) {
		return pairbook.SignedSpaceMap{}, pairbook.Mark{}, false, nil
	}
	if err != nil {
		return pairbook.SignedSpaceMap{}, pairbook.Mark{}, false, err
	}
	return decodeSpaceMap(body, version, digest)
}

func decodeSpaceMap(body []byte, version string, digest []byte) (pairbook.SignedSpaceMap, pairbook.Mark, bool, error) {
	mark, err := parseMark(version, digest)
	if err != nil {
		return pairbook.SignedSpaceMap{}, pairbook.Mark{}, false, err
	}
	var m pairbook.SignedSpaceMap
	if err := json.Unmarshal(body, &m); err != nil || m.SpaceMap.Mark() != mark.Mark {
		return pairbook.SignedSpaceMap{}, pairbook.Mark{}, false, errors.New("store: damaged space map")
	}
	return m, mark.Mark, true, nil
}

// SpaceMapSpaces is every space with a kept map.
func (s *Store) SpaceMapSpaces(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT space FROM space_maps ORDER BY space`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
