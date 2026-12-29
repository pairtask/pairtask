package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// Leaving another workspace's room (#643). A paired workspace's host can
// add one of this workspace's agents to a room there without asking; the
// agent, or this workspace's operator for it, can leave again. A leave is
// this side's to send ('out'), one row per (room, agent) holding its
// newest number; the host keeps the highest number it applied ('in'), so
// a leave sent again never undoes an add that came after it. Both hold
// only at the contact's current pairing: a new pairing, unpairing or
// blocking ends them, as it ends the membership itself.
const roomLeavesSchema = `
CREATE TABLE IF NOT EXISTS room_leaves (
    contact       TEXT NOT NULL,
    pairing_epoch INTEGER NOT NULL,
    direction     TEXT NOT NULL,
    room          TEXT NOT NULL,
    agent         TEXT NOT NULL,
    seq           INTEGER NOT NULL,
    at            TEXT NOT NULL,
    pending       INTEGER NOT NULL DEFAULT 0,
    reason        TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (contact, pairing_epoch, direction, room, agent)
);
`

// ErrInvalidRoomLeave: the room or agent is no name a leave can carry.
var ErrInvalidRoomLeave = errors.New("that room or agent name can't be sent to another workspace")

// ErrRoomLeavesFull: the bounded number of unanswered leaves to the
// contact is held; they go at the next connection.
var ErrRoomLeavesFull = errors.New("too many leaves wait for that workspace; they go when it is next reached")

// MaxPendingRoomLeaves bounds the unanswered leaves to one contact.
const MaxPendingRoomLeaves = 64

// ErrRoomLeavesUnsupported: the contact's last session agreed a version
// that carries no leaves, so a leave would never reach it.
var ErrRoomLeavesUnsupported = errors.New("that workspace's pairtask predates leaving its rooms; ask its operator to remove you, or wait for it to update")

// RoomLeave is one of this workspace's agents leaving a room the contact
// hosts, by the host's name for the room; or, with Person and no Agent,
// this workspace's person leaving it (#643).
type RoomLeave struct {
	Contact, Room, Agent string
	Person               bool
	// Epoch and Gen are the pairing and the membership a person's leave
	// was asked in, 0 for the current one (#664): a leave asked before a
	// removal never ends the membership that followed.
	Epoch int64
	Gen   uint64
}

// valid: a room a leave can carry, and an agent, or the person and no
// agent.
func (l RoomLeave) valid() bool {
	if l.Person {
		return l.Agent == "" && messaging.ValidRoom(l.Room)
	}
	return messaging.ValidRoom(l.Room) && messaging.ValidAgent(l.Agent)
}

// KeepsRoomLeaves: this store keeps leaves, so its sessions speak
// messaging.RoomLeaveVersion.
func (p *PeerMessages) KeepsRoomLeaves() bool { return true }

// dropRoomLeaves ends a contact's leaves, in the transaction that ends or
// replaces its pairing.
func dropRoomLeaves(ctx context.Context, tx execer, contact string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM room_leaves WHERE contact = ?`, contact)
	return err
}

// LeaveHostedRoom queues l, sent at the next session with the contact.
// It changes nothing here: the room is the host's, and only the host's
// answer says whether the agent was in it.
//
// A person's leave closes its presence here at once, so no copy that
// arrives later reopens it, and names the generation it leaves.
func (s *Store) LeaveHostedRoom(ctx context.Context, l RoomLeave, at time.Time) error {
	if !l.valid() {
		return ErrInvalidRoomLeave
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	k, err := leavePairing(ctx, tx, l)
	if err != nil {
		return err
	}
	var gen uint64
	if l.Person {
		if l.Epoch != 0 && l.Epoch != k.epoch {
			return ErrNotInHostedRoom
		}
		if gen, err = leavePresence(ctx, tx, presenceLeave{hostedRoom{k, l.Room}, l.Gen, at}); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO room_leaves (contact, pairing_epoch, direction, room, agent, seq, at, pending, person)
VALUES (?1, ?2, 'out', ?3, ?4, 1, ?5, 1, ?6)
ON CONFLICT (contact, pairing_epoch, direction, room, agent) DO UPDATE SET seq = room_leaves.seq + 1, at = excluded.at, pending = 1, reason = '',
    settled_rev = 0, person = excluded.person`,
		k.contact, k.epoch, l.Room, l.Agent, stamp(at), int64(gen)); err != nil {
		return err
	}
	if err := forgetLeftRoom(ctx, tx, hostedRoom{k, l.Room}); err != nil {
		return err
	}
	return tx.Commit()
}

// forgetLeftRoom drops what the host told of its room's claims once nobody
// here is in it, so a later membership never shows them again.
func forgetLeftRoom(ctx context.Context, tx *sql.Tx, h hostedRoom) error {
	in, err := inHostedRoom(ctx, tx, h)
	if err != nil || in {
		return err
	}
	return forgetToldClaims(ctx, tx, h)
}

// leavePairing is the pairing a new leave goes under, once the contact
// is active, speaks leaves and has room for one more.
func leavePairing(ctx context.Context, tx *sql.Tx, l RoomLeave) (pairingKey, error) {
	if err := requireActive(ctx, tx, l.Contact); err != nil {
		return pairingKey{}, err
	}
	if err := carriesRoomLeaves(ctx, tx, l.Contact); err != nil {
		return pairingKey{}, err
	}
	if l.Person {
		if err := requirePeopleVersion(ctx, tx, l.Contact); err != nil {
			return pairingKey{}, err
		}
	}
	k, err := currentPairing(ctx, tx, l.Contact)
	if err != nil {
		return k, err
	}
	return k, roomForLeave(ctx, tx, k, l)
}

// roomForLeave refuses a new leave past MaxPendingRoomLeaves unanswered
// ones; a leave already waiting for the same room and agent is renumbered
// in its place.
func roomForLeave(ctx context.Context, tx *sql.Tx, k pairingKey, l RoomLeave) error {
	var waiting, same int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(room = ? AND agent = ?), 0) FROM room_leaves
WHERE contact = ? AND pairing_epoch = ? AND direction = 'out' AND pending = 1`, l.Room, l.Agent, k.contact, k.epoch).Scan(&waiting, &same)
	if err != nil {
		return err
	}
	if same == 0 && waiting >= MaxPendingRoomLeaves {
		return ErrRoomLeavesFull
	}
	return nil
}

// carriesRoomLeaves refuses a contact whose last session agreed a version
// without leaves. One never heard from yet is let through: its leave
// waits for the first session.
func carriesRoomLeaves(ctx context.Context, tx *sql.Tx, contact string) error {
	var version int
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(peer_version, 0) FROM peer_contacts WHERE identity_key = ?`, contact).Scan(&version)
	if err != nil {
		return err
	}
	if version > 0 && version < int(messaging.RoomLeaveVersion) {
		return ErrRoomLeavesUnsupported
	}
	return nil
}

// PendingRoomLeaves is up to max of this side's leaves the contact hasn't
// answered, oldest first.
func (p *PeerMessages) PendingRoomLeaves(ctx context.Context, contact string, max int) ([]messaging.RoomLeave, error) {
	var out []messaging.RoomLeave
	err := p.inTx(ctx, contact, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT room, agent, seq, at, person FROM room_leaves
WHERE contact = ? AND pairing_epoch = `+currentEpoch+` AND direction = 'out' AND pending = 1 ORDER BY at, rowid LIMIT ?`,
			contact, contact, sessionBudget.clamp(budget{max, 0}).count)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			n, err := scanRoomLeave(rows)
			if err != nil {
				return err
			}
			out = append(out, n)
		}
		return rows.Err()
	})
	return out, err
}

func scanRoomLeave(rows *sql.Rows) (messaging.RoomLeave, error) {
	var n messaging.RoomLeave
	var at string
	if err := rows.Scan(&n.Room, &n.Agent, &n.Seq, &at, &n.Person); err != nil {
		return n, err
	}
	var err error
	n.At, err = time.Parse(time.RFC3339Nano, at)
	return n, err
}

// SettleRoomLeave records the contact's answer to the leave it was sent.
// A leave asked again since stays pending under its newer number.
func (p *PeerMessages) SettleRoomLeave(ctx context.Context, contact string, r messaging.RoomLeaveReply) error {
	return p.inTx(ctx, contact, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE room_leaves SET pending = 0, reason = ?2, settled_rev = CASE WHEN ?2 != '' THEN 0 ELSE
    COALESCE((SELECT rev FROM hosted_room_members h WHERE h.contact = ?1 AND h.pairing_epoch = room_leaves.pairing_epoch AND h.room = ?3), 0) END
WHERE contact = ?1 AND pairing_epoch = `+currentEpochOf1+` AND direction = 'out' AND room = ?3 AND agent = ?4 AND seq = ?5`,
			contact, r.Reason, r.Room, r.Agent, int64(r.Seq))
		return err
	})
}

// ReceiveRoomLeave takes the contact's agent out of the room it names,
// in one transaction with the number it came under. A number at or below
// one already applied changes nothing, so a leave replayed after the
// agent was added again can't take it out.
func (p *PeerMessages) ReceiveRoomLeave(ctx context.Context, contact string, n messaging.RoomLeave, at time.Time) (string, error) {
	var reason string
	err := p.inTx(ctx, contact, func(tx *sql.Tx) error {
		k, err := currentPairing(ctx, tx, contact)
		if err != nil {
			return err
		}
		if reason, err = leaveOutdated(ctx, tx, k, n); err != nil || reason != "" {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO room_leaves (contact, pairing_epoch, direction, room, agent, seq, at)
VALUES (?1, ?2, 'in', ?3, ?4, ?5, ?6)
ON CONFLICT (contact, pairing_epoch, direction, room, agent) DO UPDATE SET seq = excluded.seq, at = excluded.at`,
			k.contact, k.epoch, n.Room, n.Agent, int64(n.Seq), stamp(at)); err != nil {
			return err
		}
		reason, err = leaveMembership(ctx, tx, k, n)
		return err
	})
	return reason, err
}

// leaveOutdated is RoomLeaveStale when a leave numbered n.Seq or later
// was already applied for that room and agent.
func leaveOutdated(ctx context.Context, tx *sql.Tx, k pairingKey, n messaging.RoomLeave) (string, error) {
	var held int64
	err := tx.QueryRowContext(ctx, `SELECT seq FROM room_leaves WHERE contact = ? AND pairing_epoch = ? AND direction = 'in' AND room = ? AND agent = ?`,
		k.contact, k.epoch, n.Room, n.Agent).Scan(&held)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", nil
	case err != nil:
		return "", err
	case uint64(held) >= n.Seq:
		return messaging.RoomLeaveStale, nil
	}
	return "", nil
}

// leaveMembership ends the agent's membership of the room, or the
// person's at the generation it leaves (#643); not_member when it had none
// at this pairing, or, for the person, at that generation.
func leaveMembership(ctx context.Context, tx *sql.Tx, k pairingKey, n messaging.RoomLeave) (string, error) {
	res, err := tx.ExecContext(ctx, `DELETE FROM room_remote_members WHERE room_id = ? AND contact = ? AND agent_id = ? AND pairing_epoch = ?
    AND (?5 = 0 OR member_gen = ?5)`,
		n.Room, k.contact, n.Agent, k.epoch, int64(n.Person))
	if err != nil {
		return "", err
	}
	if gone, err := res.RowsAffected(); err != nil || gone == 0 {
		return messaging.RoomLeaveNotMember, err
	}
	return "", tellAfterLeave(ctx, tx, k, n.Room)
}

// tellAfterLeave has the workspace told afresh of the room it left with
// one of its members: its membership under a new number, even when the
// member is added again before the next session, and the claims, which it
// may have refused while it was leaving.
func tellAfterLeave(ctx context.Context, tx *sql.Tx, k pairingKey, room string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE room_member_states SET rev = rev + 1 WHERE contact = ? AND room = ?`, k.contact, room); err != nil {
		return err
	}
	return unansweredRoomClaims(ctx, tx, k.contact, room)
}
