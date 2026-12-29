package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Who has which part of a message in a paired workspace's room, as that
// room's host told this side (messaging.RoomClaims): the newest state per
// message, in the pairing it was told in. It is read beside this side's own
// claims on its copy, says whether the host has taken those up, and refuses
// a claim on a part the host reports as held. It ends no claim here: one
// that came second stays, and has its part once the host says so. The
// states of a room go when the host says nobody here is in it any more.
const roomClaimsToldSchema = `
CREATE TABLE IF NOT EXISTS room_claims_told (
    contact       TEXT NOT NULL,
    pairing_epoch INTEGER NOT NULL,
    author        INTEGER NOT NULL,
    message_id    TEXT NOT NULL,
    room          TEXT NOT NULL,
    rev           INTEGER NOT NULL,
    claims        TEXT NOT NULL,
    hidden        INTEGER NOT NULL DEFAULT 0,
    at            TEXT NOT NULL,
    received_at   TEXT NOT NULL,
    PRIMARY KEY (contact, pairing_epoch, author, message_id)
);
`

// claimsArrival is a state the contact told of a message in one of its
// rooms, and when it arrived.
type claimsArrival struct {
	k  pairingKey
	c  messaging.RoomClaims
	at time.Time
}

// ReceiveRoomClaims keeps the contact's state for a message in one of its
// rooms this side is in, when it is newer than the one held.
func (p *PeerMessages) ReceiveRoomClaims(ctx context.Context, contact string, c messaging.RoomClaims, at time.Time) (string, error) {
	var reason string
	err := p.inTx(ctx, contact, func(tx *sql.Tx) error {
		k, err := currentPairing(ctx, tx, contact)
		if err != nil {
			return err
		}
		reason, err = takeClaims(ctx, tx, claimsArrival{k, c, at})
		return err
	})
	return reason, err
}

func takeClaims(ctx context.Context, tx *sql.Tx, a claimsArrival) (string, error) {
	in, err := inHostedRoom(ctx, tx, hostedRoom{a.k, a.c.Room})
	if err != nil || !in {
		return messaging.RoomClaimsStale, err
	}
	held, err := toldRev(ctx, tx, a.k, a.c.Message)
	switch {
	case err != nil:
		return "", err
	case a.c.Rev < held:
		return messaging.RoomClaimsStale, nil
	case a.c.Rev == held:
		return "", nil // told again: kept already
	}
	if err := noticeClaimTurns(ctx, tx, a); err != nil {
		return "", err
	}
	return "", keepToldClaims(ctx, tx, a)
}

// inHostedRoom: somebody here is in the host's room, as the host last told
// it and nobody has left since. A leave counts at once, before the host
// knows of it.
func inHostedRoom(ctx context.Context, tx *sql.Tx, h hostedRoom) (bool, error) {
	p, err := readPresence(ctx, tx, h)
	if err != nil || p.open() {
		return err == nil, err
	}
	var rev int64
	var agents string
	err = tx.QueryRowContext(ctx, `SELECT rev, agents FROM hosted_room_members WHERE contact = ? AND pairing_epoch = ? AND room = ?`,
		h.contact, h.epoch, h.room).Scan(&rev, &agents)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	left, err := queryStrings(ctx, tx, `SELECT agent FROM room_leaves WHERE contact = ? AND pairing_epoch = ? AND direction = 'out' AND room = ?
AND (pending = 1 OR settled_rev >= ?)`, h.contact, h.epoch, h.room, rev)
	return slices.ContainsFunc(splitAgents(agents), func(a string) bool { return !slices.Contains(left, a) }), err
}

func toldRev(ctx context.Context, tx *sql.Tx, k pairingKey, ref messaging.ReplyRef) (uint64, error) {
	var rev int64
	err := tx.QueryRowContext(ctx, `SELECT rev FROM room_claims_told WHERE contact = ? AND pairing_epoch = ? AND author = ? AND message_id = ?`,
		k.contact, k.epoch, int(ref.Author), ref.ID).Scan(&rev)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return uint64(rev), err
}

func keepToldClaims(ctx context.Context, tx *sql.Tx, a claimsArrival) error {
	c := a.c
	claims, _ := json.Marshal(c.Claims) // strings and numbers always encode
	_, err := tx.ExecContext(ctx, `INSERT INTO room_claims_told (contact, pairing_epoch, author, message_id, room, rev, claims, hidden, at, received_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (contact, pairing_epoch, author, message_id) DO UPDATE SET room = excluded.room, rev = excluded.rev, claims = excluded.claims,
    hidden = excluded.hidden, at = excluded.at, received_at = excluded.received_at`,
		a.k.contact, a.k.epoch, int(c.Message.Author), c.Message.ID, c.Room, int64(c.Rev), string(claims), c.Hidden, stamp(c.At), stamp(a.at))
	return err
}

// forgetToldClaims drops what was told of a room this side is no longer in.
func forgetToldClaims(ctx context.Context, tx *sql.Tx, h hostedRoom) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM room_claims_told WHERE contact = ? AND pairing_epoch = ? AND room = ?`, h.contact, h.epoch, h.room)
	return err
}

// toldClaims is a host's state of one of its messages, as told here; the
// zero value for none.
type toldClaims struct {
	claims []messaging.RoomClaim
	hidden int
	at     time.Time
}

// importClaims is what the host of an imported room copy told of its
// claims; room says the import is such a copy, of a room somebody here is
// in.
func importClaims(ctx context.Context, tx *sql.Tx, imp RemoteImport) (told toldClaims, room bool, err error) {
	r, err := importRoom(ctx, tx, imp)
	if err != nil || r.post {
		return toldClaims{}, false, err
	}
	in, err := inHostedRoom(ctx, tx, hostedRoom{imp.source(), r.room}) // never for one without a room
	if err != nil || !in {
		return toldClaims{}, false, err
	}
	told, err = heldClaims(ctx, tx, imp.source(), messaging.ReplyRef{ID: imp.RemoteID, Author: messaging.ReplyBySender})
	return told, true, err
}

// heldClaims is the state held of one message; the zero value for none.
func heldClaims(ctx context.Context, tx *sql.Tx, k pairingKey, ref messaging.ReplyRef) (told toldClaims, err error) {
	var claims, at string
	err = tx.QueryRowContext(ctx, `SELECT claims, hidden, at FROM room_claims_told WHERE contact = ? AND pairing_epoch = ? AND author = ? AND message_id = ?`,
		k.contact, k.epoch, int(ref.Author), ref.ID).Scan(&claims, &told.hidden, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return toldClaims{}, nil
	}
	if err != nil {
		return toldClaims{}, err
	}
	told.at, err = time.Parse(time.RFC3339Nano, at)
	return told, errors.Join(err, json.Unmarshal([]byte(claims), &told.claims))
}

// own is what the host told of an agent's own claim on a part.
func (t toldClaims) own(c protocol.Claim) (messaging.RoomClaim, bool) {
	i := slices.IndexFunc(t.claims, func(o messaging.RoomClaim) bool {
		return o.Own && o.Agent == c.AgentID && slot{o.Task, o.Role} == slotOf(c)
	})
	if i < 0 {
		return messaging.RoomClaim{}, false
	}
	return t.claims[i], true
}

// taken: the host told that somebody else, not from here, has the part.
func (t toldClaims) taken(part slot) bool {
	return slices.ContainsFunc(t.claims, func(o messaging.RoomClaim) bool {
		return !o.Own && !o.Second && slot{o.Task, o.Role} == part
	})
}

// claimSeqs are the sequence numbers this side's claims on a contact's
// message are at, by who claimed which part.
func claimSeqs(ctx context.Context, tx *sql.Tx, k pairingKey, remoteID string) (map[protocol.Claim]uint64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT agent, role, task, seq FROM claim_notices_out WHERE contact = ? AND pairing_epoch = ? AND remote_id = ?`,
		k.contact, k.epoch, remoteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[protocol.Claim]uint64{}
	for rows.Next() {
		var c protocol.Claim
		var seq int64
		if err := rows.Scan(&c.AgentID, &c.Role, &c.Task, &seq); err != nil {
			return nil, err
		}
		out[c] = uint64(seq)
	}
	return out, rows.Err()
}

// claimWho is a claim's key in claimSeqs.
func claimWho(c protocol.Claim) protocol.Claim {
	return protocol.Claim{AgentID: c.AgentID, Role: c.Role, Task: c.Task}
}

// hostStanding is where the host has a claim made here: pending until it
// told of the claim's current state, then second or not.
func (t toldClaims) hostStanding(c protocol.Claim, seq uint64) (pending, second bool) {
	told, ok := t.own(c)
	if !ok || told.Seq != seq {
		return true, false
	}
	return false, told.Second
}

// withTold adds what a room copy's host told of its claims to this side's
// own on it: where each of ours stands there, then everyone else's.
func withTold(ctx context.Context, tx *sql.Tx, set protocol.ClaimSet, imp RemoteImport) (protocol.ClaimSet, error) {
	told, room, err := importClaims(ctx, tx, imp)
	if err != nil || !room {
		return set, err
	}
	seqs, err := claimSeqs(ctx, tx, imp.source(), imp.RemoteID)
	if err != nil {
		return set, err
	}
	for i, c := range set.Claims {
		if c.State != protocol.ClaimReleased {
			set.Claims[i].Pending, set.Claims[i].Unconfirmed = told.hostStanding(c, seqs[claimWho(c)])
		}
	}
	set = withGuests(set, told.theirs(imp.Contact))
	set.Truncated, set.Hidden = set.Total > len(set.Claims), told.hidden
	return set, nil
}

// theirs are the claims the host told of that aren't from here, each under
// the host; a holder it doesn't name has no agent and no workspace.
func (t toldClaims) theirs(host string) []protocol.Claim {
	var out []protocol.Claim
	for _, o := range t.claims {
		if o.Own {
			continue
		}
		c := protocol.Claim{Task: o.Task, Role: o.Role, State: o.State, AgentID: o.Agent, Topic: o.Topic, Unconfirmed: o.Second, ClaimedAt: t.at, Remote: &protocol.ClaimRemote{}}
		if o.Agent != "" {
			c.Remote.Workspace = host
		}
		out = append(out, c)
	}
	return out
}

// hostRefuses is why the host of an imported room copy makes a change of a
// claim on it pointless: a claim on a part somebody there has, or the end
// of a claim that came second. Reading and letting go are always possible.
func hostRefuses(ctx context.Context, tx *sql.Tx, c claimChange) error {
	if !slices.Contains([]string{protocol.TypeClaimSet, protocol.TypeClaimDone}, c.kind) {
		return nil
	}
	told, room, err := importClaims(ctx, tx, c.imp)
	if err != nil || !room {
		return err
	}
	seqs, err := claimSeqs(ctx, tx, c.imp.source(), c.imp.RemoteID)
	if err != nil {
		return err
	}
	claim := protocol.Claim{AgentID: c.req.Agent, Role: cmp.Or(c.req.Role, protocol.RoleOwner), Task: c.req.Task}
	if told.refuses(c.kind, claim, seqs[claim]) {
		return ErrClaimConflict
	}
	return nil
}

// refuses: as told, the host wouldn't take this change of a claim at seq.
func (t toldClaims) refuses(kind string, c protocol.Claim, seq uint64) bool {
	pending, second := t.hostStanding(c, seq)
	if kind == protocol.TypeClaimDone {
		return second
	}
	return pending && t.taken(slotOf(c))
}
