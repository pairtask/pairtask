package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
)

// spaceAttemptsSchema keeps the connect ID of each space connect this
// workspace began and hasn't finished, so a retry after a restart repeats
// the same attempt and converges on the same pairing.
const spaceAttemptsSchema = `
CREATE TABLE IF NOT EXISTS space_attempts (
    target     TEXT PRIMARY KEY,
    space      TEXT NOT NULL,
    connect_id BLOB NOT NULL
);
`

// spaceOperation is a space connect's exchange operation ID: the space
// and the attempt, so one attempt can't stand for another space's.
func spaceOperation(in peer.SpaceInstall) string {
	return peer.SpaceOperationPrefix + in.Space + ":" + hex.EncodeToString(in.ConnectID[:])
}

// InstallSpaceContact installs in as an epoch pairing (kind pair, mode
// epoch), through the same path a code exchange's install takes. The same
// space, connect ID, peer, pairing ID and role again is a no-op; any other
// use of that operation, or a contact already paired with the peer, is
// peer.ErrSpaceConflict and changes nothing.
func (s *Store) InstallSpaceContact(ctx context.Context, in peer.SpaceInstall) (peer.InstallResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return peer.InstallResult{}, err
	}
	defer tx.Rollback()
	result, err := installSpaceManaged(ctx, tx, in, time.Now())
	if err != nil {
		return peer.InstallResult{}, err
	}
	return result, tx.Commit()
}

// installSpace is InstallSpaceContact inside its transaction: a known
// operation answers its ledger row; a new one installs only for a peer
// with no active pairing.
func installSpace(ctx context.Context, tx *sql.Tx, in peer.SpaceInstall, at time.Time) (peer.InstallResult, error) {
	x, found, err := exchangeRow(ctx, tx, spaceOperation(in))
	if err != nil {
		return peer.InstallResult{}, err
	}
	if found {
		return replaySpace(x, in)
	}
	c, err := readAuthority(ctx, tx, in.Contact.IdentityKey)
	if err != nil {
		return peer.InstallResult{}, err
	}
	if err := spaceCanInstall(ctx, tx, in.Contact.IdentityKey, c); err != nil {
		return peer.InstallResult{}, err
	}
	x, err = recordSpace(ctx, tx, in, at)
	if err != nil {
		return peer.InstallResult{}, err
	}
	if err := retireEndedByPeer(ctx, tx, c, installing{x: x, at: at}); err != nil {
		return peer.InstallResult{}, err
	}
	return install(ctx, tx, installing{x: x, decision: peer.PairingAccepted, at: at, contact: in.Contact}, c)
}

// ErrDirectPairingHeld protects a locally held direct pairing even if the
// peer ended its side. A space cannot take it over; the operator must
// explicitly repair it or end the held direct pairing.
var ErrDirectPairingHeld = errors.New("store: direct pairing still held; repair it or explicitly end it first")

func spaceCanInstall(ctx context.Context, tx *sql.Tx, key string, c contactAuthority) error {
	if !c.active() {
		return nil
	}
	if !c.endedByPeer() {
		return peer.ErrSpaceConflict
	}
	managed, err := managedAt(ctx, tx, key, c.epoch)
	if err != nil {
		return err
	}
	if !managed {
		return ErrDirectPairingHeld
	}
	return nil
}

// retireEndedByPeer retires a pairing the other side unpaired and this
// side still holds (#507), but only after installSpace verified that it
// was itself space-managed. Direct pairings never go through this path.
func retireEndedByPeer(ctx context.Context, tx *sql.Tx, c contactAuthority, in installing) error {
	if !c.active() || !c.endedByPeer() {
		return nil
	}
	r := retirement{contact: in.x.IdentityKey, at: msgStamp(in.at), epoch: c.epoch, reason: "replaced", except: in.x.OperationID}
	if _, err := retireEpoch(ctx, tx, r); err != nil {
		return err
	}
	if err := markSpaceEnded(ctx, tx, r.contact, r.epoch); err != nil {
		return err
	}
	return refuseAddressMoves(ctx, tx, r.contact)
}

// replaySpace answers an operation already in the ledger: the same tuple
// gets what its row installed, or its retirement, and writes nothing.
func replaySpace(x peer.ExchangeRecord, in peer.SpaceInstall) (peer.InstallResult, error) {
	if !sameSpaceInstall(x, in) {
		return peer.InstallResult{}, peer.ErrSpaceConflict
	}
	return historicalResult(x), nil
}

// sameSpaceInstall: the ledger row is in's own: the same peer, role and
// pairing ID under the operation both name.
func sameSpaceInstall(x peer.ExchangeRecord, in peer.SpaceInstall) bool {
	return x.SpacePairingID != nil && x.IdentityKey == in.Contact.IdentityKey && x.Role == in.Role && bytes.Equal(x.SpacePairingID, in.PairingID[:])
}

// recordSpace writes the connect's ledger row, accepted: both members
// already verified each other before either installs.
func recordSpace(ctx context.Context, tx *sql.Tx, in peer.SpaceInstall, at time.Time) (peer.ExchangeRecord, error) {
	if in.Role != "joiner" && in.Role != "inviter" {
		return peer.ExchangeRecord{}, errors.New("store: space install role must be joiner or inviter")
	}
	mark, err := readMark(ctx, tx)
	if err != nil {
		return peer.ExchangeRecord{}, err
	}
	op := spaceOperation(in)
	x := peer.ExchangeRecord{OperationID: op, IdentityKey: in.Contact.IdentityKey, Role: in.Role, Kind: peer.KindPair, Mode: peer.ModeEpoch,
		TranscriptID: in.PairingID[:], BegunMark: uint64(mark), State: peer.ExchangeOpen}
	if err := insertExchange(ctx, tx, x, at); err != nil {
		return peer.ExchangeRecord{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE pairing_exchanges SET decision = 'accepted', decided_at = ?, space_pairing_id = ? WHERE operation_id = ?`,
		stamp(at), in.PairingID[:], op); err != nil {
		return peer.ExchangeRecord{}, err
	}
	x, _, err = exchangeRow(ctx, tx, op)
	return x, err
}

// SpaceAttempt is the one attempt this workspace keeps for target: the
// space and connect ID already kept, or space and fresh, kept now. A retry,
// even after a restart, repeats it; the caller ends it first if its space
// no longer grants target.
// HasSpaceAttempt: an attempt to connect to target is kept.
func (s *Store) HasSpaceAttempt(ctx context.Context, target string) bool {
	var one int
	return s.db.QueryRowContext(ctx, `SELECT 1 FROM space_attempts WHERE target = ?`, target).Scan(&one) == nil
}

func (s *Store) SpaceAttempt(ctx context.Context, target, space string, fresh [16]byte) (string, [16]byte, error) {
	var id [16]byte
	if _, err := s.db.ExecContext(ctx, `INSERT INTO space_attempts (target, space, connect_id) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`,
		target, space, fresh[:]); err != nil {
		return "", id, err
	}
	var kept []byte
	var keptSpace string
	if err := s.db.QueryRowContext(ctx, `SELECT space, connect_id FROM space_attempts WHERE target = ?`, target).Scan(&keptSpace, &kept); err != nil {
		return "", id, err
	}
	if len(kept) != len(id) {
		return "", id, errors.New("store: malformed space attempt")
	}
	copy(id[:], kept)
	return keptSpace, id, nil
}

// EndSpaceAttempt forgets target's attempt; one already ended is no error.
func (s *Store) EndSpaceAttempt(ctx context.Context, target string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM space_attempts WHERE target = ?`, target)
	return err
}

// ErrSpaceSuperseded: the dialer's own install lost to the pairing the other
// side's dial already installed here, which both ends keep.
var ErrSpaceSuperseded = errors.New("store: the other side's connect already paired these workspaces")

// InstallSpaceDial installs a dialer's connect. When both sides dialed and
// each already installed the other's connect as responder, the two must
// end with the same pairing: the lower key's dial wins. So if a
// space-managed pairing with the peer is already active here, installed as
// the inviter (from the peer's dial), then
//   - self lower: it is retired and this dial's pairing installed, in one
//     transaction, only while that same pairing is still the active one;
//   - self higher: it is kept, and the answer is ErrSpaceSuperseded.
//
// Anything else conflicts as before.
func (s *Store) InstallSpaceDial(ctx context.Context, in peer.SpaceInstall, selfLower bool) (peer.InstallResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return peer.InstallResult{}, err
	}
	defer tx.Rollback()
	result, err := installSpaceManaged(ctx, tx, in, time.Now())
	if !errors.Is(err, peer.ErrSpaceConflict) {
		if err != nil {
			return result, err
		}
		return result, tx.Commit()
	}
	result, err = s.resolveCrossing(ctx, tx, in, selfLower)
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}

func (s *Store) resolveCrossing(ctx context.Context, tx *sql.Tx, in peer.SpaceInstall, selfLower bool) (peer.InstallResult, error) {
	epoch, crossing, err := crossingInviter(ctx, tx, in.Contact.IdentityKey)
	if err != nil || !crossing {
		return peer.InstallResult{}, errors.Join(err, peer.ErrSpaceConflict)
	}
	if !selfLower {
		return peer.InstallResult{}, ErrSpaceSuperseded
	}
	now := time.Now()
	if retired, err := retireManaged(ctx, tx, retiring{in.Contact.IdentityKey, epoch, now}); err != nil || !retired {
		return peer.InstallResult{}, errors.Join(err, peer.ErrSpaceConflict)
	}
	return installSpaceManaged(ctx, tx, in, now)
}

// crossingInviter is the epoch of workspace's active pairing when it is
// space-managed and was installed here as the inviter: from its own dial.
func crossingInviter(ctx context.Context, tx *sql.Tx, workspace string) (int64, bool, error) {
	c, err := readAuthority(ctx, tx, workspace)
	if err != nil || !c.active() {
		return 0, false, err
	}
	managed, err := managedAt(ctx, tx, workspace, c.epoch)
	if err != nil || !managed {
		return 0, false, err // a manual pairing is never touched
	}
	inviter, err := installedAsInviter(ctx, tx, c.pairingOp)
	return c.epoch, inviter, err
}

// managedAt: workspace's pairing at epoch is space-managed.
func managedAt(ctx context.Context, tx *sql.Tx, workspace string, epoch int64) (bool, error) {
	var marked int64
	err := tx.QueryRowContext(ctx, `SELECT epoch FROM space_contacts WHERE workspace = ?`, workspace).Scan(&marked)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && marked == epoch, err
}

// installedAsInviter: the pairing operation was a space connect answered
// here, from the other side's dial.
func installedAsInviter(ctx context.Context, tx *sql.Tx, op string) (bool, error) {
	x, found, err := exchangeRow(ctx, tx, op)
	if err != nil || !found {
		return false, err
	}
	return x.Role == "inviter" && x.SpacePairingID != nil, nil
}
