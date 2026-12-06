package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
)

// Invites for links (#494). An invite keeps its secret only while it can
// take joins; withdrawal, expiry and its last use drop it (the database
// runs with secure_delete, so the old bytes are overwritten, not left in
// free pages). Each join through an invite is a row here from the moment
// its exchange committed: pending until the operator decides, then
// accepted (one use), declined, or void (withdrawn, expired, or waiting
// too long).
const linkInvitesSchema = `
CREATE TABLE IF NOT EXISTS link_invites (
    id           TEXT PRIMARY KEY,
    kind         TEXT NOT NULL,
    max_uses     INTEGER NOT NULL,
    uses         INTEGER NOT NULL DEFAULT 0,
    created_at   INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL,
    withdrawn_at INTEGER NOT NULL DEFAULT 0,
    secret       BLOB
);
CREATE TABLE IF NOT EXISTS link_invite_joins (
    operation_id TEXT PRIMARY KEY,
    invite_id    TEXT NOT NULL REFERENCES link_invites(id),
    identity_key TEXT NOT NULL,
    name         TEXT NOT NULL,
    state        TEXT NOT NULL,
    at           INTEGER NOT NULL,
    decided_at   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS link_invite_joins_by_invite ON link_invite_joins(invite_id, state);
`

// States of a join through an invite.
const (
	linkJoinPending  = "pending"
	linkJoinAccepted = "accepted"
	linkJoinDeclined = "declined"
	linkJoinVoid     = "void"
)

var _ peer.LinkInviteStore = (*Store)(nil)

// storeTime is a time as the invite tables keep it: Unix milliseconds, so
// SQL compares them in order.
func storeTime(t time.Time) int64 { return t.UnixMilli() }

// CreateLinkInvite keeps a new invite with its secret.
func (s *Store) CreateLinkInvite(ctx context.Context, v peer.LinkInvite) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO link_invites(id, kind, max_uses, created_at, expires_at, destination, secret) VALUES(?,?,?,?,?,?,?)`,
		v.ID, v.Kind, v.MaxUses, storeTime(v.CreatedAt), storeTime(v.ExpiresAt), v.Destination, v.Secret)
	return err
}

// inviteDestination is the address an invite's links point to, kept at its
// creation (#494): what a Desktop listens on while the invite is valid; empty
// for an invite made before.
var inviteDestination = struct{ table, column, decl string }{"link_invites", "destination", "TEXT NOT NULL DEFAULT ''"}

// applyInviteSchema creates the invite tables, and adds what later
// versions keep to a file made before them.
func applyInviteSchema(db *sql.DB) error {
	if _, err := db.Exec(linkInvitesSchema); err != nil {
		return err
	}
	return addMissingColumn(db, inviteDestination)
}

// LinkInvite is the invite with its secret, if it still has one, after
// ending what is due; see peer.LinkInviteStore.
func (s *Store) LinkInvite(ctx context.Context, id string, now time.Time) (peer.LinkInvite, error) {
	var v peer.LinkInvite
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := settleLinkInvites(ctx, tx, now); err != nil {
			return err
		}
		var err error
		v, err = linkInvite(ctx, tx, id, true)
		return err
	})
	return v, err
}

// LinkInvites lists every invite, newest first, without secrets.
func (s *Store) LinkInvites(ctx context.Context, now time.Time) ([]peer.LinkInvite, error) {
	var out []peer.LinkInvite
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := settleLinkInvites(ctx, tx, now); err != nil {
			return err
		}
		ids, err := linkInviteIDs(ctx, tx)
		if err != nil {
			return err
		}
		for _, id := range ids {
			v, err := linkInvite(ctx, tx, id, false)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return nil
	})
	return out, err
}

// linkInviteIDs are every invite's ID, newest first.
func linkInviteIDs(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM link_invites ORDER BY created_at DESC, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// WithdrawLinkInvite ends the invite now: no secret, and every join
// waiting through it void, its request declined.
func (s *Store) WithdrawLinkInvite(ctx context.Context, id string, at time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE link_invites SET withdrawn_at = ?, secret = NULL WHERE id = ? AND withdrawn_at = 0`, storeTime(at), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			if _, err := linkInvite(ctx, tx, id, false); err != nil {
				return err // unknown
			}
		}
		return voidLinkJoins(ctx, tx, `invite_id = ?`, id)
	})
}

// LinkDeclinesSince counts the invite's joins declined since then.
func (s *Store) LinkDeclinesSince(ctx context.Context, id string, since time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM link_invite_joins WHERE invite_id = ? AND state = ? AND decided_at >= ?`,
		id, linkJoinDeclined, storeTime(since)).Scan(&n)
	return n, err
}

// PendingLinkRequests counts the joins waiting on the operator.
func (s *Store) PendingLinkRequests(ctx context.Context, now time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM link_invite_joins WHERE state = ? AND at > ?`,
		linkJoinPending, storeTime(now.Add(-peer.LinkPendingTTL))).Scan(&n)
	return n, err
}

// linkInvite reads one invite, its secret only when asked for.
func linkInvite(ctx context.Context, q rowQuerier, id string, withSecret bool) (peer.LinkInvite, error) {
	var v peer.LinkInvite
	var created, expires, withdrawn int64
	var secret []byte
	err := q.QueryRowContext(ctx, `SELECT id, kind, max_uses, uses, created_at, expires_at, withdrawn_at, destination, secret,
        (SELECT COUNT(*) FROM link_invite_joins j WHERE j.invite_id = link_invites.id AND j.state = 'pending')
        FROM link_invites WHERE id = ?`, id).Scan(&v.ID, &v.Kind, &v.MaxUses, &v.Uses, &created, &expires, &withdrawn, &v.Destination, &secret, &v.Pending)
	if errors.Is(err, sql.ErrNoRows) {
		return v, peer.ErrNoInvitation
	}
	if err != nil {
		return v, err
	}
	v.CreatedAt, v.ExpiresAt = time.UnixMilli(created).UTC(), time.UnixMilli(expires).UTC()
	if withdrawn != 0 {
		v.WithdrawnAt = time.UnixMilli(withdrawn).UTC()
	}
	if withSecret {
		v.Secret = secret
	}
	return v, nil
}

// SettleLinkInvites ends what is due now: the broker runs it at start and
// periodically, so an idle broker drops expired secrets too.
func (s *Store) SettleLinkInvites(ctx context.Context, now time.Time) error {
	return s.inTx(ctx, func(tx *sql.Tx) error { return settleLinkInvites(ctx, tx, now) })
}

// settleLinkInvites ends what is due: secrets of expired and used-up
// invites, and joins that waited longer than peer.LinkPendingTTL or whose
// invite expired.
func settleLinkInvites(ctx context.Context, tx *sql.Tx, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `UPDATE link_invites SET secret = NULL WHERE secret IS NOT NULL AND (expires_at <= ? OR uses >= max_uses)`,
		storeTime(now)); err != nil {
		return err
	}
	return voidLinkJoins(ctx, tx, `(at <= ? OR invite_id IN (SELECT id FROM link_invites WHERE expires_at <= ?))`,
		storeTime(now.Add(-peer.LinkPendingTTL)), storeTime(now))
}

// voidLinkJoins voids the pending joins the condition selects and declines
// their requests, so nothing accepts them later.
func voidLinkJoins(ctx context.Context, tx *sql.Tx, where string, args ...any) error {
	joins, err := pendingLinkJoins(ctx, tx, where, args...)
	if err != nil {
		return err
	}
	for _, j := range joins {
		if _, err := tx.ExecContext(ctx, `UPDATE link_invite_joins SET state = ? WHERE operation_id = ?`, linkJoinVoid, j.op); err != nil {
			return err
		}
		if err := declineVoidedRequest(ctx, tx, j.identity, j.op); err != nil {
			return err
		}
	}
	return nil
}

// pendingJoin is a join waiting on the operator.
type pendingJoin struct{ op, identity string }

// pendingLinkJoins are the waiting joins the condition selects.
func pendingLinkJoins(ctx context.Context, tx *sql.Tx, where string, args ...any) ([]pendingJoin, error) {
	rows, err := tx.QueryContext(ctx, `SELECT operation_id, identity_key FROM link_invite_joins WHERE state = 'pending' AND `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var joins []pendingJoin
	for rows.Next() {
		var j pendingJoin
		if err := rows.Scan(&j.op, &j.identity); err != nil {
			return nil, err
		}
		joins = append(joins, j)
	}
	return joins, rows.Err()
}

// declineVoidedRequest declines the identity's request when the voided
// join is the very operation it waits on; any other request is left alone.
func declineVoidedRequest(ctx context.Context, tx *sql.Tx, identityKey, op string) error {
	request, err := pairingRequest(ctx, tx, identityKey)
	if errors.Is(err, peer.ErrNoPairingRequest) {
		return nil
	}
	if err != nil || request.State != peer.PairingPending {
		return err
	}
	if current, err := requestOperation(ctx, tx, request); err != nil || current != op {
		return err
	}
	_, err = decideRequest(ctx, tx, request, peer.PairingRejected)
	return err
}

// requestOperation is the operation the request waits on: its own, or for
// a request without one (an exchange from before epochs), the identity's
// latest outcome, in commit order.
func requestOperation(ctx context.Context, tx *sql.Tx, request peer.PairingRequest) (string, error) {
	if request.OperationID != "" {
		return request.OperationID, nil
	}
	var op string
	err := tx.QueryRowContext(ctx, `SELECT operation_id FROM peer_pairing_outcomes WHERE identity_key = ? ORDER BY rowid DESC LIMIT 1`, request.IdentityKey).Scan(&op)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return op, err
}

// admitLinkJoinOf admits the outcome's join through an invite, if it is one.
func admitLinkJoinOf(ctx context.Context, tx *sql.Tx, o peer.PairingOutcome) error {
	inviteID, ok := peer.LinkInviteOf(o.InvitationID)
	if !ok {
		return nil
	}
	return admitLinkJoin(ctx, tx, inviteID, o)
}

// admitLinkJoin records a join through an invite as it commits, in the
// commit's transaction: refused unless the invite still takes joins and
// has room for one more waiting request, here and on this workspace.
func admitLinkJoin(ctx context.Context, tx *sql.Tx, inviteID string, o peer.PairingOutcome) error {
	if err := settleLinkInvites(ctx, tx, o.At); err != nil {
		return err
	}
	v, err := linkInvite(ctx, tx, inviteID, true)
	if err != nil {
		return err
	}
	if err := v.Refusal(o.At); err != nil {
		return err
	}
	var waiting int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM link_invite_joins WHERE state = 'pending'`).Scan(&waiting); err != nil {
		return err
	}
	if v.Pending >= v.PendingLimit() || waiting >= peer.LinkPendingPerNode {
		return peer.ErrInviteBusy
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO link_invite_joins(operation_id, invite_id, identity_key, name, state, at) VALUES(?,?,?,?,?,?)`,
		o.OperationID, inviteID, o.IdentityKey, o.Name, linkJoinPending, storeTime(o.At))
	return err
}

// decideLinkJoin applies the operator's decision to a request's join
// through an invite, if it is one, in the decision's transaction. Accepting
// takes one use and refuses when the invite no longer can give it;
// declining is recorded for the invite's decline limit.
func decideLinkJoin(ctx context.Context, tx *sql.Tx, request peer.PairingRequest, decision peer.PairingState) error {
	if request.State != peer.PairingPending {
		return nil // decided already: the request's own decision rules apply
	}
	d, found, err := requestLinkJoin(ctx, tx, request)
	if err != nil || !found {
		return err // not waiting through an invite
	}
	if decision != peer.PairingAccepted {
		_, err := tx.ExecContext(ctx, `UPDATE link_invite_joins SET state = ?, decided_at = ? WHERE operation_id = ?`, linkJoinDeclined, storeTime(d.at), d.op)
		return err
	}
	return acceptLinkJoin(ctx, tx, d)
}

// linkDecision is the operator deciding one join through an invite: the
// exact operation the request waits on.
type linkDecision struct {
	inviteID, op string
	joinedAt, at time.Time
}

// requestLinkJoin is the waiting link join the request's own operation
// made, if it made one.
func requestLinkJoin(ctx context.Context, tx *sql.Tx, request peer.PairingRequest) (linkDecision, bool, error) {
	d := linkDecision{at: time.Now()}
	op, err := requestOperation(ctx, tx, request)
	if err != nil || op == "" {
		return d, false, err
	}
	var joined int64
	err = tx.QueryRowContext(ctx, `SELECT invite_id, operation_id, at FROM link_invite_joins WHERE operation_id = ? AND state = 'pending'`, op).Scan(&d.inviteID, &d.op, &joined)
	if errors.Is(err, sql.ErrNoRows) {
		return d, false, nil
	}
	d.joinedAt = time.UnixMilli(joined)
	return d, err == nil, err
}

func acceptLinkJoin(ctx context.Context, tx *sql.Tx, d linkDecision) error {
	v, err := linkInvite(ctx, tx, d.inviteID, false)
	if err != nil {
		return err
	}
	if err := inviteGives(v, d.at); err != nil {
		return err
	}
	if !d.at.Before(d.joinedAt.Add(peer.LinkPendingTTL)) {
		return peer.ErrLinkRequestExpired // checked here, whether or not a cleanup ran since
	}
	if _, err := tx.ExecContext(ctx, `UPDATE link_invites SET uses = uses + 1 WHERE id = ?`, d.inviteID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE link_invite_joins SET state = ?, decided_at = ? WHERE operation_id = ?`, linkJoinAccepted, storeTime(d.at), d.op); err != nil {
		return err
	}
	if v.Uses+1 < v.MaxUses {
		return nil
	}
	return endLastUse(ctx, tx, d)
}

// inviteGives is why the invite can't give a use now, nil when it can.
func inviteGives(v peer.LinkInvite, now time.Time) error {
	switch {
	case !v.WithdrawnAt.IsZero():
		return peer.ErrInviteWithdrawn
	case !now.Before(v.ExpiresAt):
		return peer.ErrInvitationExpired
	case v.Uses >= v.MaxUses:
		return peer.ErrInviteUsedUp
	}
	return nil
}

// endLastUse ends an invite on its last use: the secret goes, and every
// other join waiting through it is void.
func endLastUse(ctx context.Context, tx *sql.Tx, d linkDecision) error {
	if _, err := tx.ExecContext(ctx, `UPDATE link_invites SET secret = NULL WHERE id = ?`, d.inviteID); err != nil {
		return err
	}
	return voidLinkJoins(ctx, tx, `invite_id = ? AND operation_id != ?`, d.inviteID, d.op)
}

// inTx runs fn in one transaction, committed when fn succeeds.
func (s *Store) inTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// RequestLink is the invite a waiting request came through, and the exact
// operation it waits on.
type RequestLink struct {
	OperationID, InviteID string
}

// RequestLinks are the waiting requests that came through an invite, by
// identity: only a join that is its request's own operation counts.
func (s *Store) RequestLinks(ctx context.Context) (map[string]RequestLink, error) {
	out := map[string]RequestLink{}
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		joins, err := pendingLinkJoins(ctx, tx, `1 = 1`)
		if err != nil {
			return err
		}
		for _, j := range joins {
			link, ok, err := requestLinkOf(ctx, tx, j)
			if err != nil {
				return err
			}
			if ok {
				out[j.identity] = link
			}
		}
		return nil
	})
	return out, err
}

// requestLinkOf is the join's link when it is the identity's waiting
// request's own operation.
func requestLinkOf(ctx context.Context, tx *sql.Tx, j pendingJoin) (RequestLink, bool, error) {
	request, err := pairingRequest(ctx, tx, j.identity)
	if errors.Is(err, peer.ErrNoPairingRequest) {
		return RequestLink{}, false, nil
	}
	if err != nil || request.State != peer.PairingPending {
		return RequestLink{}, false, err
	}
	d, found, err := requestLinkJoin(ctx, tx, request)
	if err != nil || !found {
		return RequestLink{}, false, err
	}
	return RequestLink{OperationID: d.op, InviteID: d.inviteID}, d.op == j.op, nil
}

// AcceptOperation accepts the identity's request as the operator saw it:
// for a request through an invite, op must be the operation it waits on,
// else nothing changes (peer.ErrStaleDecision).
func (s *Store) AcceptOperation(ctx context.Context, identityKey, op string) (peer.PairingRequest, error) {
	return s.decideShown(ctx, shownDecision{identityKey, op, peer.PairingAccepted})
}

// RejectOperation declines the identity's request as the operator saw it.
func (s *Store) RejectOperation(ctx context.Context, identityKey, op string) (peer.PairingRequest, error) {
	return s.decideShown(ctx, shownDecision{identityKey, op, peer.PairingRejected})
}

// shownStill refuses a decision that doesn't match the waiting request as
// it is now: one through an invite needs its very operation; a named
// operation needs a request waiting on it (a request from a code names
// none, and keeps its decision by identity). A request already decided is
// left to the decision's own replay rules.
func shownStill(ctx context.Context, tx *sql.Tx, request peer.PairingRequest, op string) error {
	if op != "" {
		if repair, err := shownRepair(ctx, tx, request, op); repair || err != nil {
			return err
		}
	}
	if request.State != peer.PairingPending {
		return nil
	}
	link, found, err := requestLinkJoin(ctx, tx, request)
	if err != nil {
		return err
	}
	if !shownMatches(link.op, op, found) {
		return peer.ErrStaleDecision
	}
	return nil
}

// shownRepair pins a repair decision to its displayed open candidate,
// even if retirement cleared the request mirror. Legacy link invitations
// still use their own operation, through the original link check.
func shownRepair(ctx context.Context, tx *sql.Tx, request peer.PairingRequest, op string) (bool, error) {
	x, found, err := exchangeRow(ctx, tx, op)
	if err != nil {
		return false, err
	}
	namedRepair := found && x.Kind == peer.KindRepair
	if request.Kind != peer.KindRepair && !namedRepair {
		return false, nil
	}
	if op != request.OperationID {
		return true, peer.ErrStaleDecision
	}
	if !found || x.State != peer.ExchangeOpen {
		return true, peer.ErrStaleDecision
	}
	return true, nil
}

// shownMatches: the named operation is the one the request waits on, or
// none was named for a request through no invite.
func shownMatches(current, named string, throughInvite bool) bool {
	if current == named {
		return true
	}
	return !throughInvite && named == ""
}
