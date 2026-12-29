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

// Who has which part of a room message, told to the room's guests. This
// side, the room's host, reads every member's claims together
// (room_claims.go) and tells each guest workspace the state of a message
// whole.
//
// room_claim_states holds, per (contact, message), the state last computed
// and the revision the contact answered. A claim's change marks the state
// as owed in its own transaction, for every workspace in the room; so do
// a guest's notice and a change of which agents are shared with it, as
// that decides whom it may see. The state is computed when a session asks
// for it. The revision only grows, and an answer counts for the pairing it
// was given in. A workspace that left is told nothing; what it was told
// before counts as unanswered from then on.
//
// The empty message marks a contact whose claimed messages were owed at
// once in its pairing: those claimed before this side told states, or
// before the contact could hear them.
const roomClaimStatesSchema = `
CREATE TABLE IF NOT EXISTS room_claim_states (
    contact     TEXT NOT NULL,
    message_id  TEXT NOT NULL,
    rev         INTEGER NOT NULL DEFAULT 0,
    owed        INTEGER NOT NULL DEFAULT 1,
    claims      TEXT NOT NULL DEFAULT '',
    hidden      INTEGER NOT NULL DEFAULT 0,
    at          TEXT NOT NULL DEFAULT '',
    acked_rev   INTEGER NOT NULL DEFAULT 0,
    acked_epoch INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (contact, message_id)
);
`

// firstClaimStates is how many claimed messages a contact is owed at once.
const firstClaimStates = 64

// KeepsRoomClaims: this store keeps claim states, so its sessions speak
// messaging.RoomClaimsVersion.
func (p *PeerMessages) KeepsRoomClaims() bool { return true }

// oweRoomClaims marks a message's state as owed to every workspace in its
// room now; nothing for a message without a room.
func oweRoomClaims(ctx context.Context, tx *sql.Tx, messageID string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO room_claim_states (contact, message_id)
SELECT DISTINCT r.contact, mm.message_id FROM message_metadata mm JOIN room_remote_members r ON r.room_id = mm.room `+currentMemberJoin+`
WHERE mm.message_id = ? AND COALESCE(mm.room, '') != ''
ON CONFLICT (contact, message_id) DO UPDATE SET owed = 1`, messageID)
	return err
}

// oweAllRoomClaims marks every state kept for the contact as owed: what it
// may see of them changed.
func oweAllRoomClaims(ctx context.Context, tx *sql.Tx, contact string) error {
	_, err := tx.ExecContext(ctx, `UPDATE room_claim_states SET owed = 1 WHERE contact = ? AND message_id != ''`, contact)
	return err
}

// unansweredRoomClaims takes the contact's answers for a room it left as
// not given: it forgets those states, and is told afresh if it comes back.
func unansweredRoomClaims(ctx context.Context, tx *sql.Tx, contact, room string) error {
	_, err := tx.ExecContext(ctx, `UPDATE room_claim_states SET acked_epoch = 0 WHERE contact = ?
AND message_id IN (SELECT message_id FROM message_metadata WHERE room = ?)`, contact, room)
	return err
}

// oweFirstRoomClaims owes a contact the newest claimed messages it has a
// copy of, once per pairing.
func oweFirstRoomClaims(ctx context.Context, tx *sql.Tx, k pairingKey) error {
	res, err := tx.ExecContext(ctx, `INSERT INTO room_claim_states (contact, message_id, owed, acked_epoch) VALUES (?1, '', 0, ?2)
ON CONFLICT (contact, message_id) DO UPDATE SET acked_epoch = excluded.acked_epoch WHERE acked_epoch != excluded.acked_epoch`, k.contact, k.epoch)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO room_claim_states (contact, message_id)
SELECT ?1, c.id FROM (SELECT operator_message_id AS id, MAX(claimed_at) AS at FROM claims GROUP BY 1
    UNION ALL SELECT message_id, MAX(at) FROM remote_claims GROUP BY 1
    UNION ALL SELECT operator_message_id, MAX(assigned_at) FROM assignments GROUP BY 1) c
JOIN message_metadata mm ON mm.message_id = c.id AND COALESCE(mm.room, '') != ''
WHERE EXISTS (SELECT 1 FROM peer_messages pm WHERE pm.contact = ?1 AND pm.pairing_epoch = ?2 AND pm.direction = 'out' AND pm.message_id = c.id)
GROUP BY c.id ORDER BY MAX(c.at) DESC LIMIT ?3
ON CONFLICT (contact, message_id) DO UPDATE SET owed = 1`, k.contact, k.epoch, firstClaimStates)
	return err
}

// claimState is one row of room_claim_states.
type claimState struct {
	message    string
	rev, acked int64
	ackedEpoch int64
	claims     string
	hidden     int
	at         string
}

// PendingRoomClaims computes the states owed to the contact and returns up
// to max it still has to be told, the oldest owed first.
func (p *PeerMessages) PendingRoomClaims(ctx context.Context, contact string, max int) ([]messaging.RoomClaims, error) {
	var out []messaging.RoomClaims
	err := p.inTx(ctx, contact, func(tx *sql.Tx) error {
		k, err := currentPairing(ctx, tx, contact)
		if err != nil {
			return err
		}
		if err := oweFirstRoomClaims(ctx, tx, k); err != nil {
			return err
		}
		states, err := unansweredClaimStates(ctx, tx, k)
		if err != nil {
			return err
		}
		for _, s := range states {
			if len(out) >= max {
				return nil
			}
			told, ok, err := tellClaims(ctx, tx, k, s)
			if err != nil {
				return err
			}
			if ok {
				out = append(out, told)
			}
		}
		return nil
	})
	return out, err
}

// claimStatesOwed are the contact's (?1) states that are owed or not
// answered in its pairing (?2), of messages it knows, in rooms it is in.
const claimStatesOwed = ` FROM room_claim_states s JOIN message_metadata mm ON mm.message_id = s.message_id
WHERE s.contact = ?1 AND s.message_id != '' AND (s.owed = 1 OR s.acked_epoch != ?2 OR s.acked_rev < s.rev)
AND EXISTS (SELECT 1 FROM room_remote_members r WHERE r.contact = ?1 AND r.pairing_epoch = ?2 AND r.room_id = mm.room)
AND (EXISTS (SELECT 1 FROM peer_messages pm WHERE pm.contact = ?1 AND pm.pairing_epoch = ?2 AND pm.direction = 'out' AND pm.message_id = s.message_id)
    OR EXISTS (SELECT 1 FROM remote_imports ri WHERE ri.contact = ?1 AND ri.pairing_epoch = ?2 AND ri.local_id = s.message_id))`

// RoomClaimsWaiting: the contact still has to be told of claims, and its
// pairtask can hear of them.
func (p *PeerMessages) RoomClaimsWaiting(ctx context.Context, contact string) (bool, error) {
	var epoch, n int64
	err := p.db.QueryRowContext(ctx, `SELECT pairing_epoch FROM peer_contacts WHERE identity_key = ? AND unpaired_at = '' AND peer_version >= ?`,
		contact, int(messaging.RoomClaimsVersion)).Scan(&epoch)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	err = p.db.QueryRowContext(ctx, `SELECT COUNT(*)`+claimStatesOwed, contact, epoch).Scan(&n)
	return n > 0, err
}

func unansweredClaimStates(ctx context.Context, tx *sql.Tx, k pairingKey) ([]claimState, error) {
	rows, err := tx.QueryContext(ctx, `SELECT s.message_id, s.rev, s.acked_rev, s.acked_epoch, s.claims, s.hidden, s.at`+claimStatesOwed+` ORDER BY s.rowid`, k.contact, k.epoch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []claimState
	for rows.Next() {
		var s claimState
		if err := rows.Scan(&s.message, &s.rev, &s.acked, &s.ackedEpoch, &s.claims, &s.hidden, &s.at); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// tellClaims brings one state up to date and returns it as it is sent; ok
// is false when the contact has answered exactly that already.
func tellClaims(ctx context.Context, tx *sql.Tx, k pairingKey, s claimState) (told messaging.RoomClaims, ok bool, err error) {
	if told.Claims, told.Hidden, err = claimsSeenBy(ctx, tx, k, s.message); err != nil {
		return told, false, err
	}
	if s, err = keepClaimState(ctx, tx, k.contact, s.with(told)); err != nil || s.answered(k.epoch) {
		return told, false, err
	}
	if told.Message, err = copyReply(ctx, tx, k.contact, s.message); err != nil {
		return told, false, err
	}
	told.Rev = uint64(s.rev)
	told.At, err = time.Parse(time.RFC3339Nano, s.at)
	err = errors.Join(err, tx.QueryRowContext(ctx, `SELECT room FROM message_metadata WHERE message_id = ?`, s.message).Scan(&told.Room))
	return told, err == nil, err
}

// with is the state holding what is told now, under a new revision when
// that differs.
func (s claimState) with(told messaging.RoomClaims) claimState {
	body, _ := json.Marshal(told.Claims) // strings and numbers always encode
	if text := string(body); text != s.claims || told.Hidden != s.hidden {
		s.rev, s.claims, s.hidden, s.at = s.rev+1, text, told.Hidden, stamp(time.Now())
	}
	return s
}

// answered: the contact answered this revision in its pairing.
func (s claimState) answered(epoch int64) bool { return s.ackedEpoch == epoch && s.acked >= s.rev }

func keepClaimState(ctx context.Context, tx *sql.Tx, contact string, s claimState) (claimState, error) {
	_, err := tx.ExecContext(ctx, `UPDATE room_claim_states SET owed = 0, rev = ?, claims = ?, hidden = ?, at = ? WHERE contact = ? AND message_id = ?`,
		s.rev, s.claims, s.hidden, s.at, contact, s.message)
	return s, err
}

// claimsSeenBy is where a message's claims stand as the contact may see
// them: its own agents', and this side's that are shared with it, by name.
// Any other holder is hidden: said to have the part when the contact knows
// the task, the reply or one it claimed, and else only counted.
func claimsSeenBy(ctx context.Context, tx *sql.Tx, k pairingKey, messageID string) ([]messaging.RoomClaim, int, error) {
	all, err := standingClaims(ctx, tx, messageID)
	if err != nil {
		return nil, 0, err
	}
	shared, err := queryStrings(ctx, tx, `SELECT agent FROM peer_grants WHERE contact = ? AND pairing_epoch = ?`, k.contact, k.epoch)
	if err != nil {
		return nil, 0, err
	}
	v := claimViewer{contact: k.contact, shared: shared, tasks: map[string]bool{protocol.TaskReply: true}}
	for _, c := range all {
		if v.owns(c.Claim) {
			v.tasks[c.Task] = true
		}
	}
	claims, hidden := v.view(all)
	return claims, hidden, nil
}

// standingClaim is a claim that has its part or came second, and for a
// guest's the sequence number of the notice it reflects.
type standingClaim struct {
	protocol.Claim
	seq uint64
}

// standingClaims are a room message's claims that aren't released, this
// side's first.
func standingClaims(ctx context.Context, tx *sql.Tx, messageID string) ([]standingClaim, error) {
	out, err := localStanding(ctx, tx, messageID)
	if err != nil {
		return nil, err
	}
	guests, err := guestClaims(ctx, tx, messageID)
	if err != nil {
		return nil, err
	}
	own, err := ownSlots(ctx, tx, messageID)
	if err != nil {
		return nil, err
	}
	for i, c := range confirmed(own, guests) {
		if c.State != protocol.ClaimReleased {
			out = append(out, standingClaim{c, guests[i].seq})
		}
	}
	return out, nil
}

// localStanding are the claims of agents here: a tag that assigns the reply
// holds it like a claim.
func localStanding(ctx context.Context, tx *sql.Tx, messageID string) ([]standingClaim, error) {
	rows, err := tx.QueryContext(ctx, `SELECT task, role, agent_id, state, topic FROM claims WHERE operator_message_id = ?1 AND state != 'released'
UNION ALL SELECT task, 'owner', agent_id, CASE state WHEN 'done' THEN 'done' ELSE 'active' END, '' FROM assignments WHERE operator_message_id = ?1 AND state != 'released'
ORDER BY 1, 2, 3`, messageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []standingClaim
	for rows.Next() {
		var c standingClaim
		if err := rows.Scan(&c.Task, &c.Role, &c.AgentID, &c.State, &c.Topic); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// claimViewer is one guest workspace reading a message's claims: which of
// this side's agents it may see, and the tasks it knows of.
type claimViewer struct {
	contact string
	shared  []string
	tasks   map[string]bool
}

func (v claimViewer) owns(c protocol.Claim) bool {
	return c.Remote != nil && c.Remote.Workspace == v.contact
}

// sees: the viewer may read who has the claim.
func (v claimViewer) sees(c protocol.Claim) bool {
	return v.owns(c) || c.Remote == nil && slices.Contains(v.shared, c.AgentID)
}

// view is the claims as the viewer reads them, the holders first, and how
// many parts it is told nothing of but that they are taken.
func (v claimViewer) view(all []standingClaim) (claims []messaging.RoomClaim, hidden int) {
	parts := map[slot]bool{}
	for _, c := range all {
		switch part := slotOf(c.Claim); {
		case v.sees(c.Claim):
			claims = append(claims, v.named(c, parts[part]))
			parts[part] = parts[part] || !c.Unconfirmed
		case c.Unconfirmed || parts[part]:
			// a guest behind a holder, or a second assignee, is told of no one
		case v.tasks[c.Task]:
			claims = append(claims, messaging.RoomClaim{Task: c.Task, Role: c.Role, State: c.State})
			parts[part] = true
		default:
			hidden++
		}
	}
	if over := len(claims) - messaging.MaxRoomClaims; over > 0 {
		claims, hidden = mostRelevant(claims)[:messaging.MaxRoomClaims], hidden+over
	}
	slices.SortStableFunc(claims, func(a, b messaging.RoomClaim) int { return cmp.Compare(boolInt(a.Second), boolInt(b.Second)) })
	return claims, hidden
}

// mostRelevant puts first what a full state must not lose: the viewer's
// own claims, then the others on the same parts, which say why one of them
// came second.
func mostRelevant(claims []messaging.RoomClaim) []messaging.RoomClaim {
	own := map[slot]bool{}
	for _, c := range claims {
		if c.Own {
			own[slot{c.Task, c.Role}] = true
		}
	}
	rank := func(c messaging.RoomClaim) int { return 2 - boolInt(own[slot{c.Task, c.Role}]) - boolInt(c.Own) }
	slices.SortStableFunc(claims, func(a, b messaging.RoomClaim) int { return cmp.Compare(rank(a), rank(b)) })
	return claims
}

// named is a claim the viewer sees, second when it is or when somebody it
// was told of has the part.
func (v claimViewer) named(c standingClaim, held bool) messaging.RoomClaim {
	out := messaging.RoomClaim{Task: c.Task, Role: c.Role, State: c.State, Agent: c.AgentID, Topic: c.Topic, Second: c.Unconfirmed || held}
	if v.owns(c.Claim) {
		out.Own, out.Seq = true, c.seq
	}
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SettleRoomClaims records the contact's answer: it holds that revision, or
// a later one, in its current pairing.
func (p *PeerMessages) SettleRoomClaims(ctx context.Context, contact string, r messaging.RoomClaimsReply) error {
	return p.inTx(ctx, contact, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE room_claim_states SET acked_rev = ?2, acked_epoch = `+currentEpochOf1+`
WHERE contact = ?1 AND rev >= ?2 AND message_id = CASE WHEN ?3 = ?4 THEN ?5
    ELSE (SELECT local_id FROM remote_imports WHERE contact = ?1 AND pairing_epoch = `+currentEpochOf1+` AND remote_id = ?5) END`,
			contact, int64(r.Rev), int(r.Message.Author), int(messaging.ReplyBySender), r.Message.ID)
		return err
	})
}

// RoomClaimContacts are the workspaces owed a state of any of the messages.
func (s *Store) RoomClaimContacts(ctx context.Context, messages []string) ([]string, error) {
	ids, _ := json.Marshal(messages) // a []string always encodes
	return s.column(ctx, `SELECT DISTINCT contact FROM room_claim_states WHERE owed = 1 AND message_id IN (SELECT value FROM json_each(?)) ORDER BY contact`, string(ids))
}
