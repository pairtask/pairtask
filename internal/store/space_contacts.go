package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
)

// Space-managed contacts (Pairbook v1). A contact a space connect
// installed is managed: the reconciler may retire it when no space grants
// it any more. The mark records the pairing epoch it installed, written
// in the install's own transaction, so a retire never ends a newer pairing
// (a manual one, say). A refusal is the operator's own pause or unpair of
// a workspace: contact-wide, in every space and both directions, kept
// across restarts, until the operator resumes it or pairs it by code.

const spaceContactsSchema = `
CREATE TABLE IF NOT EXISTS space_contacts (
    workspace    TEXT PRIMARY KEY,
    epoch        INTEGER NOT NULL,
    installed_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS space_refusals (
    workspace TEXT PRIMARY KEY,
    at        TEXT NOT NULL,
    source    TEXT NOT NULL DEFAULT 'operator', -- operator: recorded when it happened; seeded: from before space connects existed
    reason    TEXT -- pause, block (#507) or detach (#585); NULL only until classifyRefusals reads it, at open
);
CREATE TABLE IF NOT EXISTS space_connect_intents (
    workspace TEXT PRIMARY KEY,
    space     TEXT NOT NULL,
    at        TEXT NOT NULL
);
-- Each operator Connect that recorded an intent, by its request ID: a
-- retry of that request is not a new choice and never records it again.
CREATE TABLE IF NOT EXISTS space_connect_ops (
    message_id TEXT PRIMARY KEY,
    workspace  TEXT NOT NULL,
    space      TEXT NOT NULL,
    at         TEXT NOT NULL
);
`

// ErrSpaceRefused: the operator refused this workspace (paused or
// blocked it), so no space connects it.
var ErrSpaceRefused = errors.New("store: the operator refused this workspace")

// SpaceRefused: the operator refused workspace.
func (s *Store) SpaceRefused(ctx context.Context, workspace string) (bool, error) {
	return spaceRefused(ctx, s.db, workspace)
}

func spaceRefused(ctx context.Context, q rowQuerier, workspace string) (bool, error) {
	var refused bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM space_refusals WHERE workspace = ?)`, workspace).Scan(&refused)
	return refused, err
}

// spaceRefusalsSeeded names the one-time seeding in schema_steps.
const spaceRefusalsSeeded = "space_refusals_seeded"

// seedSpaceRefusals carries the operator's decisions made before space
// connects existed into refusals, once: every contact already unpaired or
// paused. The seeding and its schema step commit together, so a crash
// between them can't skip it, and no later open seeds again, so an
// automatic retire is never taken for the operator's decision.
func seedSpaceRefusals(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var done bool
	if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM schema_steps WHERE name = ?)`, spaceRefusalsSeeded).Scan(&done); err != nil || done {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO space_refusals (workspace, at, source)
SELECT identity_key, CASE WHEN unpaired_at != '' THEN unpaired_at ELSE paused_at END, 'seeded'
FROM peer_contacts WHERE unpaired_at != '' OR paused_at != ''
ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO schema_steps (name, applied_at) VALUES (?, ?)`, spaceRefusalsSeeded, msgStamp(time.Now())); err != nil {
		return err
	}
	return tx.Commit()
}

// seedDetaches carries the operator's unpairs made before #585 into
// detaches, at every open: a contact whose current pairing ended by an
// operator's unpair operation (its durable result names this epoch and
// time), with no refusal now and no Allow since. A pause or a block stays;
// an ending no operator asked for (a space's retirement) is never taken for
// a detach (codex-1's review of #589). A Connect since made a new pairing, which
// no longer matches; one that failed put the detach back anyway.
func seedDetaches(db *sql.DB) error {
	_, err := db.Exec(`INSERT INTO space_refusals (workspace, at, source, reason)
SELECT c.identity_key, c.unpaired_at, 'seeded', ?1 FROM peer_contacts c
WHERE c.unpaired_at != '' AND EXISTS (SELECT 1 FROM contact_unpair_results r JOIN operator_contact_requests o ON o.operation_id = r.operation_id
    WHERE o.contact = c.identity_key AND o.op = ?2 AND r.changed = 1 AND r.pairing_epoch = c.pairing_epoch AND r.unpaired_at = c.unpaired_at)
  AND NOT EXISTS (SELECT 1 FROM space_connect_intents i WHERE i.workspace = c.identity_key)
  AND NOT EXISTS (SELECT 1 FROM operator_contact_requests a WHERE a.contact = c.identity_key AND a.op = ?3 AND a.created_at >= c.unpaired_at)
ON CONFLICT DO NOTHING`, refusalDetach, "unpair", "allow")
	return err
}

// SpaceDetached are the workspaces the operator detached by an unpair
// (#585), for the views: an ending without one was a space's retirement.
func (s *Store) SpaceDetached(ctx context.Context) (map[string]bool, error) {
	return s.workspaceSet(ctx, `SELECT workspace FROM space_refusals WHERE reason = ?`, refusalDetach)
}

// SpaceRefusals are the workspaces the operator refused, sorted.
func (s *Store) SpaceRefusals(ctx context.Context) ([]string, error) {
	return s.workspaces(ctx, `SELECT workspace FROM space_refusals ORDER BY workspace`)
}

// workspaces is query's one column of workspace keys, in its order.
func (s *Store) workspaces(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var w string
		if err := rows.Scan(&w); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// workspaceSet is query's workspace keys as a set.
func (s *Store) workspaceSet(ctx context.Context, query string, args ...any) (map[string]bool, error) {
	list, err := s.workspaces(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(list))
	for _, w := range list {
		out[w] = true
	}
	return out, nil
}

// A refusal is a pause, which a resume or an unpair ends; a block, which
// only Allow or pairing by code lifts (#507); or a detach: an unpair, a
// choice to detach, which no space undoes until the operator connects
// through one (use_space) or pairs by code (#585).
const (
	refusalPause  = "pause"
	refusalBlock  = "block"
	refusalDetach = "detach"
)

// detachSpace records the operator's unpair as a detach: a pause becomes
// one, and a block stays a block. A Connect chosen before ends with it.
func detachSpace(ctx context.Context, tx *sql.Tx, workspace string, at time.Time) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM space_connect_intents WHERE workspace = ?`, workspace); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO space_refusals (workspace, at, reason) VALUES (?1, ?2, ?3)
ON CONFLICT (workspace) DO UPDATE SET at = ?2, reason = ?3, source = 'operator' WHERE reason = ?4`, workspace, msgStamp(at), refusalDetach, refusalPause)
	return err
}

// LiftDetach ends workspace's detach and any intent, as if it had never
// been unpaired; lifted is false when there was none. Connect doesn't use
// it: a Connect keeps the detach and admits one space through an intent.
func (s *Store) LiftDetach(ctx context.Context, workspace string) (bool, error) {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM space_connect_intents WHERE workspace = ?`, workspace); err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM space_refusals WHERE workspace = ? AND reason = ?`, workspace, refusalDetach)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// detachedIn: workspace's refusal is a detach.
func detachedIn(ctx context.Context, tx *sql.Tx, workspace string) (bool, error) {
	var reason string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(reason, '') FROM space_refusals WHERE workspace = ?`, workspace).Scan(&reason)
	if err != nil {
		return false, ignoreNoRows(err)
	}
	return reason == refusalDetach, nil
}

// intendedThrough: the operator's Connect for workspace names space.
func intendedThrough(ctx context.Context, tx *sql.Tx, workspace, space string) (bool, error) {
	chosen, ok, err := connectIntent(ctx, tx, workspace)
	return err == nil && ok && chosen == space, err
}

// Intent is the operator's Connect through Space for Workspace, made while
// its contact was at Generation, by the request with ID.
type Intent struct {
	ID, Workspace, Space string
	Generation           int64
	At                   time.Time
}

// ErrConnectReplayed: the request already recorded its Connect once; a
// retry of it is not a new choice, so nothing is recorded again (codex-1's
// review of #589: a retry must not undo a later Unpair).
var ErrConnectReplayed = errors.New("this Connect request was already handled")

// IntendConnect records the operator's Connect through space for a
// detached workspace (#585): its detach then admits a pairing through that
// space only, whichever side dials, and no other; the install that makes
// it ends both. It holds only while the contact is still at generation, as
// the operator saw it: an unpair since is a newer choice, and recorded is
// false.
func (s *Store) IntendConnect(ctx context.Context, i Intent) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if err := reserveConnect(ctx, tx, i); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO space_connect_intents (workspace, space, at)
SELECT ?1, ?2, ?3 WHERE EXISTS (SELECT 1 FROM peer_contacts WHERE identity_key = ?1 AND generation = ?4)
ON CONFLICT (workspace) DO UPDATE SET space = ?2, at = ?3`, i.Workspace, i.Space, msgStamp(i.At), i.Generation)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err // not recorded: the reservation goes with it
	}
	return true, tx.Commit()
}

// ReserveConnect keeps the request's ID for a Connect that switches a live
// pairing, so a retry of it, on whatever branch, is known as one; a
// Connect that records an intent keeps its ID in IntendConnect.
func (s *Store) ReserveConnect(ctx context.Context, i Intent) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := reserveConnect(ctx, tx, i); err != nil {
		return err
	}
	return tx.Commit()
}

// reserveConnect keeps the request's ID, or says it was handled before.
func reserveConnect(ctx context.Context, tx *sql.Tx, i Intent) error {
	res, err := tx.ExecContext(ctx, `INSERT INTO space_connect_ops (message_id, workspace, space, at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		i.ID, i.Workspace, i.Space, msgStamp(i.At))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrConnectReplayed)
	}
	return nil
}

// DropIntent ends the operator's Connect i, for one that didn't go
// through; a choice made since, of any space, stays.
func (s *Store) DropIntent(ctx context.Context, i Intent) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM space_connect_intents WHERE workspace = ? AND space = ? AND at = ?`, i.Workspace, i.Space, msgStamp(i.At))
	return err
}

// ConnectIntent is the space the operator chose to connect workspace
// through, if they chose one.
func (s *Store) ConnectIntent(ctx context.Context, workspace string) (string, bool, error) {
	return connectIntent(ctx, s.db, workspace)
}

func connectIntent(ctx context.Context, q rowQuerier, workspace string) (string, bool, error) {
	var space string
	err := q.QueryRowContext(ctx, `SELECT space FROM space_connect_intents WHERE workspace = ?`, workspace).Scan(&space)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return space, err == nil, err
}

// admittedDetach: workspace is detached, and the operator chose to connect
// it through space; the detach and the intent end with the pairing it
// admits, in the install's own transaction.
func admittedDetach(ctx context.Context, tx *sql.Tx, workspace, space string) (bool, error) {
	detached, err := detachedIn(ctx, tx, workspace)
	if err != nil || !detached {
		return false, err
	}
	chosen, err := intendedThrough(ctx, tx, workspace, space)
	if err != nil || !chosen {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM space_connect_intents WHERE workspace = ?`, workspace); err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM space_refusals WHERE workspace = ? AND reason = ?`, workspace, refusalDetach)
	return err == nil, err
}

// pauseSpace records the operator's pause of workspace as a refusal; a
// block already there stays a block.
func pauseSpace(ctx context.Context, tx *sql.Tx, workspace string, at time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO space_refusals (workspace, at, reason) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`,
		workspace, msgStamp(at), refusalPause)
	return err
}

// unpauseSpace ends workspace's pause refusal and leaves a block.
func unpauseSpace(ctx context.Context, tx *sql.Tx, workspace string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM space_refusals WHERE workspace = ? AND reason = ?`, workspace, refusalPause)
	return err
}

// blockSpace records the operator's block of workspace, at the time of
// the block: a pause becomes one, and an older block keeps its time.
func blockSpace(ctx context.Context, tx *sql.Tx, workspace string, at time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO space_refusals (workspace, at, reason) VALUES (?1, ?2, ?3)
ON CONFLICT (workspace) DO UPDATE SET at = ?2, reason = ?3, source = 'operator' WHERE reason != ?3`, workspace, msgStamp(at), refusalBlock)
	return err
}

// unblockSpace lifts workspace's block and leaves a pause; lifted is
// false when there was none.
func unblockSpace(ctx context.Context, tx *sql.Tx, workspace string) (bool, error) {
	res, err := tx.ExecContext(ctx, `DELETE FROM space_refusals WHERE workspace = ? AND reason = ?`, workspace, refusalBlock)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// allowSpace lifts every refusal of workspace, and any Connect chosen:
// pairing by code does.
func allowSpace(ctx context.Context, tx *sql.Tx, workspace string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM space_connect_intents WHERE workspace = ?`, workspace); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM space_refusals WHERE workspace = ?`, workspace)
	return err
}

// classifyRefusals gives each refusal from before #507 its reason, at
// open and so before any contact changes: a pause when its contact is
// paused and paired, else a block, as the unpair that wrote it then
// meant. Every later write names its reason, so this reads a row once.
func classifyRefusals(db *sql.DB) error {
	missing, err := columnMissing(db, "space_refusals", "reason")
	if err != nil {
		return err
	}
	if missing {
		if err := addColumn(db, "space_refusals", "reason", "TEXT"); err != nil {
			return err
		}
	}
	_, err = db.Exec(`UPDATE space_refusals SET reason = CASE WHEN EXISTS (SELECT 1 FROM peer_contacts c
    WHERE c.identity_key = space_refusals.workspace AND c.paused_at != '' AND c.unpaired_at = '') THEN ?1 ELSE ?2 END
WHERE reason IS NULL`, refusalPause, refusalBlock)
	return err
}

// SpaceBlock is a workspace the operator blocked, when, and whether the
// block was recorded as it happened (operator) or carried over (seeded).
type SpaceBlock struct {
	Workspace, Source string
	At                time.Time
}

// SpaceBlocks are the workspaces the operator blocked, sorted.
func (s *Store) SpaceBlocks(ctx context.Context) ([]SpaceBlock, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT workspace, at, source FROM space_refusals WHERE reason = ? ORDER BY workspace`, refusalBlock)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SpaceBlock
	for rows.Next() {
		var b SpaceBlock
		var at string
		if err := rows.Scan(&b.Workspace, &at, &b.Source); err != nil {
			return nil, err
		}
		if b.At, err = time.Parse(time.RFC3339Nano, at); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// markManaged records, in the install's transaction, that the contact's
// current pairing is space-managed.
func markManaged(ctx context.Context, tx *sql.Tx, workspace string, at time.Time) error {
	c, err := readPairing(ctx, tx, workspace)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO space_contacts (workspace, epoch, installed_at) VALUES (?1, ?2, ?3)
ON CONFLICT (workspace) DO UPDATE SET epoch = ?2, installed_at = ?3`, workspace, c.epoch, msgStamp(at))
	return err
}

// ManagedSpaceContacts are the space-managed contacts and the pairing epoch
// each was installed at.
// SpaceManagedNow are the contacts whose current pairing a space made and
// manages: the mark is for the pairing they hold now, and it isn't ended.
// A pairing made by hand, by code or by link, is never in it.
func (s *Store) SpaceManagedNow(ctx context.Context) (map[string]bool, error) {
	return s.workspaceSet(ctx, `SELECT s.workspace FROM space_contacts s JOIN peer_contacts c
ON c.identity_key = s.workspace AND c.pairing_epoch = s.epoch WHERE c.unpaired_at = ''`)
}

// SpaceManagedContact reports whether this contact's current pairing
// was installed by a space, not merely listed in one.
func (s *Store) SpaceManagedContact(ctx context.Context, workspace string) (bool, error) {
	var managed bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM space_contacts s JOIN peer_contacts c
ON c.identity_key = s.workspace AND c.pairing_epoch = s.epoch WHERE s.workspace = ? AND c.unpaired_at = '')`, workspace).Scan(&managed)
	return managed, err
}

func (s *Store) ManagedSpaceContacts(ctx context.Context) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT workspace, epoch FROM space_contacts`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var w string
		var epoch int64
		if err := rows.Scan(&w, &epoch); err != nil {
			return nil, err
		}
		out[w] = epoch
	}
	return out, rows.Err()
}

// RetireSpaceContact ends the space-managed pairing of workspace at epoch,
// in one transaction: only if it is still managed at that epoch and still
// that contact's current, live pairing. A newer pairing is left alone and
// only the stale mark goes. The peer is told, as for any unpair; no
// refusal is recorded, so a later grant connects again.
func (s *Store) RetireSpaceContact(ctx context.Context, workspace string, epoch int64, at time.Time) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	retired, err := retireManaged(ctx, tx, retiring{workspace, epoch, at})
	if err != nil {
		return false, err
	}
	return retired, tx.Commit()
}

// retiring is one retire: the workspace, the epoch it was marked managed
// at, and when.
type retiring struct {
	workspace string
	epoch     int64
	at        time.Time
}

func retireManaged(ctx context.Context, tx *sql.Tx, r retiring) (bool, error) {
	ours, err := markedAt(ctx, tx, r)
	if err != nil || !ours {
		return false, err // not managed, or managed at another epoch: not this retire's
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM space_contacts WHERE workspace = ?`, r.workspace); err != nil {
		return false, err
	}
	c, err := readPairing(ctx, tx, r.workspace)
	if err != nil || !c.liveAt(r.epoch) {
		return false, err // a newer pairing, or already ended
	}
	if _, err := unpairNow(ctx, tx, ContactUnpair{Contact: r.workspace, At: r.at}, &c); err != nil {
		return false, err
	}
	return true, markSpaceEnded(ctx, tx, r.workspace, r.epoch)
}

// markedAt: the workspace is marked managed at the retire's epoch.
func markedAt(ctx context.Context, tx *sql.Tx, r retiring) (bool, error) {
	var marked int64
	err := tx.QueryRowContext(ctx, `SELECT epoch FROM space_contacts WHERE workspace = ?`, r.workspace).Scan(&marked)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && marked == r.epoch, err
}

// liveAt: the contact's current pairing is epoch, and not ended.
func (c pairingRow) liveAt(epoch int64) bool {
	return c.epoch == epoch && c.unpairedAt == ""
}

// refusedFor refuses a pairing with a refused workspace, unless it is the
// one the operator's Connect chose: a detached workspace through the space
// chosen (#585).
func refusedFor(ctx context.Context, tx *sql.Tx, in peer.SpaceInstall) error {
	refused, err := spaceRefused(ctx, tx, in.Contact.IdentityKey)
	if err != nil || !refused {
		return err
	}
	admitted, err := admittedDetach(ctx, tx, in.Contact.IdentityKey, in.Space)
	if err != nil || admitted {
		return err
	}
	return ErrSpaceRefused
}

// installSpaceManaged is installSpace for a refused workspace's refusal,
// the managed mark, and the shares that come back over a pairing made
// again (#638), in the same transaction.
func installSpaceManaged(ctx context.Context, tx *sql.Tx, in peer.SpaceInstall, at time.Time) (peer.InstallResult, error) {
	if err := refusedFor(ctx, tx, in); err != nil {
		return peer.InstallResult{}, err
	}
	result, err := installSpace(ctx, tx, in, at)
	if err != nil || result.Exchange.State != peer.ExchangeInstalled {
		return result, err
	}
	if err := markManaged(ctx, tx, in.Contact.IdentityKey, at); err != nil || !result.Changed {
		return result, err
	}
	person, err := personIn(ctx, tx, in.Space, in.Contact.IdentityKey)
	if err != nil {
		return result, err
	}
	result.SharedAgain, err = restoreShares(ctx, tx, spacePairing{in.Contact.IdentityKey, result.Epoch, in.Space, person}, at)
	return result, err
}
