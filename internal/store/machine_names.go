package store

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"

	"github.com/pairtask/pairtask/pairbook"
)

// Machine names (pairtask#557): this machine's own name record, signed by
// its key, and the verified records other machines sent about themselves.
// Display only: routing and authorization stay on keys.
const machineNamesSchema = `
CREATE TABLE IF NOT EXISTS machine_names (
    workspace TEXT PRIMARY KEY,
    name      TEXT NOT NULL,
    seq       INTEGER NOT NULL,
    at        INTEGER NOT NULL,
    key       BLOB NOT NULL,
    sig       BLOB NOT NULL
);
`

// MachineName is the kept record for workspace, or a zero one.
func (s *Store) MachineName(ctx context.Context, workspace string) (pairbook.SignedName, error) {
	return oneMachineName(s.db.QueryRowContext(ctx, machineNameQuery+` WHERE workspace = ?`, workspace))
}

const machineNameQuery = `SELECT workspace, name, seq, at, key, sig FROM machine_names`

// oneMachineName is row's record, or a zero one when there is none.
func oneMachineName(row *sql.Row) (pairbook.SignedName, error) {
	r, err := scanMachineName(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return pairbook.SignedName{}, nil
	}
	return r, err
}

func scanMachineName(scan func(...any) error) (pairbook.SignedName, error) {
	var r pairbook.SignedName
	var seq int64
	var key, sig []byte
	if err := scan(&r.Workspace, &r.Name, &seq, &r.At, &key, &sig); err != nil {
		return pairbook.SignedName{}, err
	}
	r.Seq, r.Key, r.Sig = uint64(seq), ed25519.PublicKey(key), sig
	return r, nil
}

// KeepMachineName keeps candidate for workspace when it verifies against
// that key ID and is newer than the record kept, in one transaction. It
// returns the record kept afterwards and why a candidate was refused; a
// refused candidate never clears the record before.
func (s *Store) KeepMachineName(ctx context.Context, workspace string, candidate pairbook.SignedName) (pairbook.SignedName, error) {
	if err := candidate.Verify(workspace); err != nil {
		return s.MachineName(ctx, workspace)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return pairbook.SignedName{}, err
	}
	defer tx.Rollback()
	previous, err := machineNameIn(ctx, tx, workspace)
	if err != nil {
		return pairbook.SignedName{}, err
	}
	kept, verdict := pairbook.Newer(previous, candidate)
	if verdict != nil || kept.Seq == previous.Seq {
		return kept, verdict
	}
	if seqOverflows(kept.Seq) {
		return previous, pairbook.ErrInvalid
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO machine_names (workspace, name, seq, at, key, sig) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (workspace) DO UPDATE SET name = excluded.name, seq = excluded.seq, at = excluded.at, key = excluded.key, sig = excluded.sig`,
		workspace, kept.Name, int64(kept.Seq), kept.At, []byte(kept.Key), kept.Sig)
	if err != nil {
		return previous, err
	}
	return kept, tx.Commit()
}

func machineNameIn(ctx context.Context, tx *sql.Tx, workspace string) (pairbook.SignedName, error) {
	return oneMachineName(tx.QueryRowContext(ctx, machineNameQuery+` WHERE workspace = ?`, workspace))
}

// seqOverflows: SQLite keeps a signed 64-bit integer, so a Seq past it
// can't be kept exactly.
func seqOverflows(seq uint64) bool { return seq > 1<<63-1 }

// MachineNames is every kept record, by workspace.
func (s *Store) MachineNames(ctx context.Context) (map[string]pairbook.SignedName, error) {
	rows, err := s.db.QueryContext(ctx, machineNameQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]pairbook.SignedName{}
	for rows.Next() {
		r, err := scanMachineName(rows.Scan)
		if err != nil {
			return nil, err
		}
		out[r.Workspace] = r
	}
	return out, rows.Err()
}
