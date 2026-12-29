package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Claims in a room across workspaces. A guest's claim on a room message
// reaches its host as a notice (#419) and is kept in remote_claims. The
// host is the one place that sees every member's claims, so for a message
// in a room here they are read together, and one slot, a task and role, is
// one holder's whoever it is: the first the host recorded. A guest told of
// no conflict (its pairtask can't hear of one yet) keeps its claim, which
// is then shown as unconfirmed, and holds the slot once the holder lets go.
//
// Only a current pairing's claims count, and only on messages with a room:
// any other message to a paired workspace keeps its claims where they were.

// guestClaimsFrom selects the guests' claims on room messages, by the ID
// the message has here.
const guestClaimsFrom = ` FROM remote_claims rc
JOIN peer_contacts c ON c.identity_key = rc.contact AND c.pairing_epoch = rc.pairing_epoch AND c.unpaired_at = ''
JOIN message_metadata mm ON mm.message_id = rc.message_id AND COALESCE(mm.room, '') != ''`

// guestClaim is one guest's claim, the sequence number of the notice it is
// from, and when it took its slot: its place in the order this side
// recorded them, 0 while it takes none: released, or finished while
// somebody else had the slot.
type guestClaim struct {
	protocol.Claim
	seq   uint64
	taken int64
}

// slot is what one holder has: a task in one role.
type slot struct{ task, role string }

func slotOf(c protocol.Claim) slot { return slot{c.Task, c.Role} }

// guestClaims are the guests' claims on a room message here, first taken
// first.
func guestClaims(ctx context.Context, q rowsQuerier, messageID string) ([]guestClaim, error) {
	rows, err := q.QueryContext(ctx, `SELECT rc.contact, rc.agent, rc.role, rc.task, rc.state, rc.at, rc.seq, rc.taken`+guestClaimsFrom+`
WHERE rc.message_id = ? ORDER BY rc.taken, rc.at, rc.contact, rc.agent`, messageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []guestClaim
	for rows.Next() {
		g := guestClaim{Claim: protocol.Claim{OperatorMessageID: messageID, Remote: &protocol.ClaimRemote{}}}
		var at string
		if err := rows.Scan(&g.Remote.Workspace, &g.AgentID, &g.Role, &g.Task, &g.State, &at, &g.seq, &g.taken); err != nil {
			return nil, err
		}
		if g.ClaimedAt, err = time.Parse(time.RFC3339Nano, at); err != nil {
			return nil, fmt.Errorf("guest claim time: %w", err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// confirmed marks the guests' claims that came to a slot already held, by
// a local claim in own or by a guest before them.
func confirmed(own map[slot]bool, guests []guestClaim) []protocol.Claim {
	out := make([]protocol.Claim, 0, len(guests))
	for _, g := range guests {
		part := slotOf(g.Claim)
		g.Unconfirmed = g.State != protocol.ClaimReleased && (own[part] || g.taken == 0)
		own[part] = own[part] || g.taken > 0
		out = append(out, g.Claim)
	}
	return out
}

// withGuests adds the guests' claims to a message's own, held ones first,
// within the same bound.
func withGuests(set protocol.ClaimSet, guests []protocol.Claim) protocol.ClaimSet {
	set.Claims = append(set.Claims, guests...)
	set.Total += len(guests)
	slices.SortStableFunc(set.Claims, claimOrder)
	set.Claims = set.Claims[:min(len(set.Claims), protocol.ClaimsPerMessage)]
	return set
}

// allGuests are all the guests' claims on a room message here, marked;
// more than a page shows.
func allGuests(ctx context.Context, q rowsQuerier, messageID string) ([]protocol.Claim, error) {
	guests, err := guestClaims(ctx, q, messageID)
	if err != nil || len(guests) == 0 {
		return nil, err
	}
	own, err := ownSlots(ctx, q, messageID)
	if err != nil {
		return nil, err
	}
	return confirmed(own, guests), nil
}

// claimOrder puts held claims before released ones, each by age.
func claimOrder(a, b protocol.Claim) int {
	if ra, rb := a.State == protocol.ClaimReleased, b.State == protocol.ClaimReleased; ra != rb {
		if ra {
			return 1
		}
		return -1
	}
	return a.ClaimedAt.Compare(b.ClaimedAt)
}

// ownSlots are the slots a message's local claims and assignments hold.
func ownSlots(ctx context.Context, q rowsQuerier, messageID string) (map[slot]bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT task, role FROM claims WHERE operator_message_id = ?1 AND state != 'released'
UNION SELECT task, ?2 FROM assignments WHERE operator_message_id = ?1 AND state != 'released'`, messageID, protocol.RoleOwner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[slot]bool{}
	for rows.Next() {
		var s slot
		if err := rows.Scan(&s.task, &s.role); err != nil {
			return nil, err
		}
		out[s] = true
	}
	return out, rows.Err()
}

// guestsHold: a guest holds the slot the request asks for.
func guestsHold(ctx context.Context, tx *sql.Tx, req ClaimRequest) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*)`+guestClaimsFrom+`
WHERE rc.message_id = ? AND rc.task = ? AND rc.role = ? AND rc.taken > 0`, req.MessageID, req.Task, req.Role).Scan(&n)
	return n > 0, err
}

// guestHoldingReply is the guest that has a message's reply as owner and
// hasn't finished it, as agent@workspace; none for one that came second.
func (s *Store) guestHoldingReply(ctx context.Context, messageID string) ([]string, error) {
	guests, err := allGuests(ctx, s.db, messageID)
	if err != nil {
		return nil, err
	}
	reply := slot{protocol.TaskReply, protocol.RoleOwner}
	i := slices.IndexFunc(guests, func(c protocol.Claim) bool { return slotOf(c) == reply && confirmedActive(c) })
	if i < 0 {
		return nil, nil
	}
	c := guests[i]
	return s.column(ctx, `SELECT ?1 || '@' || COALESCE(NULLIF(local_name, ''), NULLIF(name, ''), identity_key) FROM peer_contacts WHERE identity_key = ?2`,
		c.AgentID, c.Remote.Workspace)
}

// confirmedActive: the claim has its slot and works on it.
func confirmedActive(c protocol.Claim) bool {
	return !c.Unconfirmed && c.State == protocol.ClaimActive
}

// RoomPosts are those of the messages that are in a room here, each once.
func (s *Store) RoomPosts(ctx context.Context, messages []string) ([]string, error) {
	ids, _ := json.Marshal(messages) // a []string always encodes
	return s.column(ctx, `SELECT message_id FROM message_metadata WHERE message_id IN (SELECT value FROM json_each(?)) AND COALESCE(room, '') != ''
ORDER BY message_id`, string(ids))
}

// finishedSecond: the notice says done, and somebody else has the slot now.
// That claim never gets it later: its work is over.
func finishedSecond(ctx context.Context, tx *sql.Tx, t toldClaim) (bool, error) {
	if t.n.State != protocol.ClaimDone {
		return false, nil
	}
	own, err := ownSlots(ctx, tx, t.n.MessageID)
	if err != nil || own[slot{t.n.Task, t.n.Role}] {
		return err == nil, err
	}
	guests, err := guestClaims(ctx, tx, t.n.MessageID)
	for _, g := range guests {
		if g.taken == 0 || slotOf(g.Claim) != (slot{t.n.Task, t.n.Role}) {
			continue
		}
		return g.Remote.Workspace != t.k.contact || g.AgentID != t.n.Agent, err
	}
	return false, err
}

// addTakenColumn adds that order to a database made before it; its table
// exists only once afterTransition made it.
func addTakenColumn(db *sql.DB) error {
	return addMissingColumn(db, struct{ table, column, decl string }{"remote_claims", "taken", "INTEGER NOT NULL DEFAULT 0"})
}

// seedTaken gives the claims kept before their order was a place in it, as
// they were first recorded.
func seedTaken(tx *sql.Tx) error {
	_, err := tx.Exec(`UPDATE remote_claims SET taken = rowid WHERE state != 'released'`)
	return err
}
