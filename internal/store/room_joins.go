package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// Group room joins (#628). A space's group may have one room, hosted by
// the workspace that claimed it in the directory. A member's workspace
// asks that host, over their paired link, to admit some of its agents to
// that one room; the host's operator accepts or declines. A request names
// the room exactly and admits nobody: an agent shared for another reason
// has asked for nothing. Both sides' notices hold only at the contact's
// current pairing: a new pairing, unpairing or blocking ends them.
const roomJoinsSchema = `
CREATE TABLE IF NOT EXISTS room_join_notices (
    contact       TEXT NOT NULL,
    pairing_epoch INTEGER NOT NULL,
    direction     TEXT NOT NULL,
    side          INTEGER NOT NULL,
    space         TEXT NOT NULL,
    grp           TEXT NOT NULL,
    claim         TEXT NOT NULL,
    room          TEXT NOT NULL,
    state         TEXT NOT NULL,
    seq           INTEGER NOT NULL,
    request_seq   INTEGER NOT NULL,
    at            TEXT NOT NULL,
    agents        TEXT NOT NULL DEFAULT '',
    pending       INTEGER NOT NULL DEFAULT 0,
    reason        TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (contact, pairing_epoch, direction, side, space, grp, claim)
);
CREATE TABLE IF NOT EXISTS group_room_links (
    space     TEXT NOT NULL,
    grp       TEXT NOT NULL,
    claim     TEXT NOT NULL,
    room      TEXT NOT NULL,
    name      TEXT NOT NULL DEFAULT '',
    linked_at TEXT NOT NULL,
    PRIMARY KEY (space, grp)
);
`

// Whose notice a row is: this side's to send, or the contact's as held.
const (
	joinOut = "out"
	joinIn  = "in"
)

// MaxPendingRoomJoins bounds the undecided requests held from one contact.
const MaxPendingRoomJoins = 16

var (
	// ErrRoomJoinsUnsupported refuses a request to a contact whose last
	// session agreed a version that carries no join requests.
	ErrRoomJoinsUnsupported = errors.New("that workspace's pairtask predates group room requests; it needs to update first")
	// ErrRoomJoinChanged: the request decided on is no longer the one held.
	ErrRoomJoinChanged = errors.New("that request changed; look at it again")
	// ErrNoRoomJoin: there is no such request.
	ErrNoRoomJoin = errors.New("no such request to join a group room")
)

// Roster is what the verified map of a space says about a group.
type Roster int

const (
	// RosterUnavailable: no verified map is held now. Nothing is decided on
	// it: a request stays as it is.
	RosterUnavailable Roster = iota
	RosterMember             // this workspace's person and the contact's are both in the group
	RosterNotMember          // the map is held and one of them is not
)

// RosterCheck answers from memory, never from this database: the store
// may ask while it holds other work.
type RosterCheck func(space, group, contact string) Roster

// joinRoster is the store's roster check, shared by every PeerMessages.
type joinRoster struct {
	mu    sync.RWMutex
	check RosterCheck
}

func (r *joinRoster) ask(space, group, contact string) Roster {
	r.mu.RLock()
	check := r.check
	r.mu.RUnlock()
	if check == nil {
		return RosterUnavailable
	}
	return check(space, group, contact)
}

// SetRosterCheck gives the store the verified maps' answer for join
// requests. Without one every roster is unavailable.
func (s *Store) SetRosterCheck(check RosterCheck) {
	s.roster.mu.Lock()
	s.roster.check = check
	s.roster.mu.Unlock()
}

// KeepsRoomJoins: this store keeps join notices, so its sessions speak
// messaging.RoomJoinVersion.
func (p *PeerMessages) KeepsRoomJoins() bool { return true }

// dropRoomJoins ends a contact's join notices, in the transaction that
// ends or replaces its pairing.
func dropRoomJoins(ctx context.Context, tx execer, contact string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM room_join_notices WHERE contact = ?`, contact)
	return err
}

// joinRow is one notice as kept.
type joinRow struct {
	k         pairingKey
	direction string
	n         messaging.RoomJoin
}

const joinRowKey = ` contact = ? AND pairing_epoch = ? AND direction = ? AND side = ? AND space = ? AND grp = ? AND claim = ?`

func (r joinRow) keyArgs() []any {
	return []any{r.k.contact, r.k.epoch, r.direction, int(r.n.Side), r.n.Space, r.n.Group, r.n.Claim}
}

// held is the notice kept under r's key; found is false when none is.
func (r joinRow) held(ctx context.Context, tx *sql.Tx) (messaging.RoomJoin, bool, error) {
	n := messaging.RoomJoin{Side: r.n.Side, Space: r.n.Space, Group: r.n.Group, Claim: r.n.Claim}
	var at, agents string
	err := tx.QueryRowContext(ctx, `SELECT room, state, seq, request_seq, at, agents FROM room_join_notices WHERE`+joinRowKey, r.keyArgs()...).
		Scan(&n.Room, &n.State, &n.Seq, &n.RequestSeq, &at, &agents)
	if errors.Is(err, sql.ErrNoRows) {
		return n, false, nil
	}
	if err != nil {
		return n, false, err
	}
	n.Agents = splitList(agents)
	n.At, err = time.Parse(time.RFC3339Nano, at)
	return n, true, err
}

// keep stores r's notice in place of any held under its key. One of this
// side's is then pending again, with no answer yet.
func (r joinRow) keep(ctx context.Context, tx *sql.Tx) error {
	pending := 0
	if r.direction == joinOut {
		pending = 1
	}
	args := append(r.keyArgs(), r.n.Room, r.n.State, int64(r.n.Seq), int64(r.n.RequestSeq), msgStamp(r.n.At), strings.Join(r.n.Agents, "\n"), pending)
	_, err := tx.ExecContext(ctx, `INSERT INTO room_join_notices (contact, pairing_epoch, direction, side, space, grp, claim, room, state, seq, request_seq, at, agents, pending)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (contact, pairing_epoch, direction, side, space, grp, claim) DO UPDATE SET
    room = excluded.room, state = excluded.state, seq = excluded.seq, request_seq = excluded.request_seq, at = excluded.at,
    agents = excluded.agents, pending = excluded.pending, reason = ''`, args...)
	return err
}

// sameJoin: a and b are one notice. Times compare as instants.
func sameJoin(a, b messaging.RoomJoin) bool {
	return a.Side == b.Side && a.Room == b.Room && a.State == b.State && a.Seq == b.Seq && a.RequestSeq == b.RequestSeq &&
		a.At.Equal(b.At) && slices.Equal(a.Agents, b.Agents)
}

// PendingRoomJoins is up to max of this side's notices the contact hasn't
// answered, oldest first.
func (p *PeerMessages) PendingRoomJoins(ctx context.Context, contact string, max int) ([]messaging.RoomJoin, error) {
	var out []messaging.RoomJoin
	err := p.inTx(ctx, contact, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT side, space, grp, claim, room, state, seq, request_seq, at, agents FROM room_join_notices
WHERE contact = ? AND pairing_epoch = `+currentEpoch+` AND direction = 'out' AND side = 2 AND pending = 1 ORDER BY at, rowid LIMIT ?`,
			contact, contact, sessionBudget.clamp(budget{max, 0}).count)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			n, err := scanRoomJoin(rows)
			if err != nil {
				return err
			}
			out = append(out, n)
		}
		return rows.Err()
	})
	return out, err
}

// scanRoomJoin reads one notice in the column order side … agents.
func scanRoomJoin(rows *sql.Rows) (messaging.RoomJoin, error) {
	var n messaging.RoomJoin
	var side int
	var at, agents string
	if err := rows.Scan(&side, &n.Space, &n.Group, &n.Claim, &n.Room, &n.State, &n.Seq, &n.RequestSeq, &at, &agents); err != nil {
		return n, err
	}
	n.Side, n.Agents = byte(side), splitList(agents)
	var err error
	n.At, err = time.Parse(time.RFC3339Nano, at)
	return n, err
}

// SettleRoomJoin records the contact's answer to the notice it was sent:
// kept there, or dropped for good with its reason. A notice that changed
// since stays pending with its newer state.
func (p *PeerMessages) SettleRoomJoin(ctx context.Context, contact string, r messaging.RoomJoinReply) error {
	return p.inTx(ctx, contact, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE room_join_notices SET pending = 0, reason = ?
WHERE contact = ? AND pairing_epoch = `+currentEpoch+` AND direction = 'out' AND side = ? AND space = ? AND grp = ? AND claim = ? AND seq = ? AND request_seq = ?`,
			r.Reason, contact, contact, int(r.Side), r.Space, r.Group, r.Claim, int64(r.Seq), int64(r.RequestSeq))
		return err
	})
}

// ReceiveRoomJoin takes the contact's notice. A member's request is kept
// for the operator when this workspace hosts that very room and the
// verified map doesn't rule the two out; a host's outcome when it answers
// this side's request as it stands. The reason says why a notice is
// dropped for good.
func (p *PeerMessages) ReceiveRoomJoin(ctx context.Context, contact string, n messaging.RoomJoin, at time.Time) (string, error) {
	if n.Side == messaging.RoomJoinMember {
		// Asking to join was retired (#643): no room here takes requests,
		// so an older peer's ask is answered as for a room not hosted
		// here, and nothing is kept for anyone to answer.
		return messaging.RoomJoinNotHost, nil
	}
	roster := RosterUnavailable
	var reason string
	err := p.inTx(ctx, contact, func(tx *sql.Tx) error {
		k, err := currentPairing(ctx, tx, contact)
		if err != nil {
			return err
		}
		row := joinRow{k, joinIn, n}
		if reason, err = row.unwanted(ctx, tx, roster); err != nil || reason != "" {
			return err
		}
		if reason, err = row.superseded(ctx, tx); err != nil || reason != "" {
			return err
		}
		return row.keep(ctx, tx)
	})
	return reason, err
}

// unwanted is why r's notice is none this side takes at all.
func (r joinRow) unwanted(ctx context.Context, tx *sql.Tx, roster Roster) (string, error) {
	if r.n.Side == messaging.RoomJoinHost {
		return r.unasked(ctx, tx)
	}
	var hosted bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM group_room_links WHERE space = ? AND grp = ? AND claim = ? AND room = ?)`,
		r.n.Space, r.n.Group, r.n.Claim, r.n.Room).Scan(&hosted)
	switch {
	case err != nil:
		return "", err
	case !hosted:
		return messaging.RoomJoinNotHost, nil
	case roster == RosterNotMember && r.n.State == messaging.RoomJoinAsked:
		// Only a request needs the roster. A withdrawal is taken from
		// anyone who asked, so an old request can't outlive its person's
		// removal and come back with them.
		return messaging.RoomJoinNotMember, nil
	}
	return "", nil
}

// unasked: a host's outcome answers this side's request only as it stands
// now: asked, under the sequence number the outcome names, for that room,
// and adding none but agents it named.
func (r joinRow) unasked(ctx context.Context, tx *sql.Tx) (string, error) {
	mine := joinRow{r.k, joinOut, messaging.RoomJoin{Side: messaging.RoomJoinMember, Space: r.n.Space, Group: r.n.Group, Claim: r.n.Claim}}
	asked, found, err := mine.held(ctx, tx)
	if err != nil {
		return "", err
	}
	if !found || !answersAsk(r.n, asked) {
		return messaging.RoomJoinUnknownRequest, nil
	}
	return "", nil
}

// answersAsk: outcome is for the request asked as it stands, and adds only
// agents it named.
func answersAsk(outcome, asked messaging.RoomJoin) bool {
	if asked.State != messaging.RoomJoinAsked || asked.Seq != outcome.RequestSeq {
		return false
	}
	if asked.Room != outcome.Room {
		return false
	}
	for _, a := range outcome.Agents { // the host adds only agents that asked
		if !slices.Contains(asked.Agents, a) {
			return false
		}
	}
	return true
}

// superseded is why r's notice doesn't replace the one held: older, the
// same number with another content, or one request too many.
func (r joinRow) superseded(ctx context.Context, tx *sql.Tx) (string, error) {
	held, found, err := r.held(ctx, tx)
	if err != nil {
		return "", err
	}
	if found {
		if reason := outdated(r.n, held); reason != "" {
			return reason, nil
		}
	}
	if !takesSlot(r.n) {
		return "", nil // only a request takes a slot: a withdrawal frees one
	}
	full, err := r.full(ctx, tx)
	if err != nil || !full {
		return "", err
	}
	return messaging.RoomJoinFull, nil
}

// outdated is why n doesn't replace held under the same key: older, or
// the same number with another content. The same notice again is fine.
func outdated(n, held messaging.RoomJoin) string {
	if n.Seq < held.Seq {
		return messaging.RoomJoinStale
	}
	if n.Seq == held.Seq && !sameJoin(n, held) {
		return messaging.RoomJoinConflict
	}
	return ""
}

// takesSlot: n is a member's request, which the pending bound counts.
func takesSlot(n messaging.RoomJoin) bool {
	return n.Side == messaging.RoomJoinMember && n.State == messaging.RoomJoinAsked
}

// full: the contact already has the bounded number of other undecided
// requests for rooms still hosted here. This claim's own row doesn't
// count against itself, and a request for a link since retired holds no
// slot.
func (r joinRow) full(ctx context.Context, tx *sql.Tx) (bool, error) {
	var undecided int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM room_join_notices i WHERE i.contact = ? AND i.pairing_epoch = ? AND i.direction = 'in' AND i.side = 1 AND i.state = 'asked'
AND NOT (i.space = ? AND i.grp = ? AND i.claim = ?)
AND EXISTS (SELECT 1 FROM group_room_links l WHERE l.space = i.space AND l.grp = i.grp AND l.claim = i.claim)
AND NOT EXISTS (SELECT 1 FROM room_join_notices o WHERE o.contact = i.contact AND o.pairing_epoch = i.pairing_epoch AND o.direction = 'out' AND o.side = 2
    AND o.space = i.space AND o.grp = i.grp AND o.claim = i.claim AND o.request_seq = i.seq)`, r.k.contact, r.k.epoch, r.n.Space, r.n.Group, r.n.Claim).Scan(&undecided)
	return undecided >= MaxPendingRoomJoins, err
}
