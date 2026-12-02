package store

import (
	"context"
	"slices"
	"time"
)

// What a Desktop's invite listener serves (#494): it listens at the
// addresses of the valid invites, and at an address it admits a machine's
// settlement while that machine joined through an invite made for it and
// its decision hasn't reached it, or reached it less than InviteSettleGrace
// ago (operator, 2026-12-01: 15 minutes), never past InviteSettleMax.

// InviteSettleGrace is how long, after a decision reached the joiner, the
// listener stays for it; InviteSettleMax bounds a join's settlement.
const (
	InviteSettleGrace = 15 * time.Minute
	InviteSettleMax   = 7 * 24 * time.Hour
)

// InviteListening is the addresses to listen at now, and per address the
// invites a join may name and the machines whose settlement is admitted.
type InviteListening struct {
	Destinations []string
	invites      map[string]map[string]bool
	settles      map[string]map[string]bool
}

// Invite: a join through invite is admitted at destination. Whether the
// invite still has room is the join's own check (BeginLink).
func (l InviteListening) Invite(destination, invite string) bool { return l.invites[destination][invite] }

// Settles: identity's settlement is admitted at destination.
func (l InviteListening) Settles(destination, identity string) bool { return l.settles[destination][identity] }

// InviteListening reads what the listener serves at now. It only reads.
func (s *Store) InviteListening(ctx context.Context, now time.Time) (InviteListening, error) {
	l := InviteListening{invites: map[string]map[string]bool{}, settles: map[string]map[string]bool{}}
	if err := l.addInvites(ctx, s.db, now); err != nil {
		return l, err
	}
	if err := l.addSettlements(ctx, s.db, now); err != nil {
		return l, err
	}
	for _, m := range []map[string]map[string]bool{l.invites, l.settles} {
		for d := range m {
			l.Destinations = append(l.Destinations, d)
		}
	}
	slices.Sort(l.Destinations)
	l.Destinations = slices.Compact(l.Destinations)
	return l, nil
}

// addInvites notes each valid invite at its address.
func (l *InviteListening) addInvites(ctx context.Context, q rowsQuerier, now time.Time) error {
	rows, err := q.QueryContext(ctx, `SELECT destination, id FROM link_invites
WHERE destination != '' AND withdrawn_at = 0 AND expires_at > ? AND uses < max_uses`, storeTime(now))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var destination, id string
		if err := rows.Scan(&destination, &id); err != nil {
			return err
		}
		note(l.invites, destination, id)
	}
	return rows.Err()
}

// addSettlements notes each join still owed its decision, or delivered it
// within the grace, at its invite's address. Delivery is the join's own
// operation's (pairing_exchanges), never the machine's latest pairing: a
// later pairing of the same machine, through another invite or address,
// neither restarts nor ends this join's grace.
func (l *InviteListening) addSettlements(ctx context.Context, q rowsQuerier, now time.Time) error {
	rows, err := q.QueryContext(ctx, `SELECT i.destination, j.identity_key, j.state, x.operation_id IS NOT NULL, COALESCE(x.delivered_at, '')
FROM link_invite_joins j JOIN link_invites i ON i.id = j.invite_id
LEFT JOIN pairing_exchanges x ON x.operation_id = j.operation_id
WHERE i.destination != '' AND j.state != ? AND j.at > ?`, linkJoinVoid, storeTime(now.Add(-InviteSettleMax)))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var destination, identity string
		var join joinDelivery
		if err := rows.Scan(&destination, &identity, &join.state, &join.recorded, &join.delivered); err != nil {
			return err
		}
		if join.settleOpen(now) {
			note(l.settles, destination, identity)
		}
	}
	return rows.Err()
}

// joinDelivery is where a join's decision stands on its way to the joiner.
type joinDelivery struct {
	state     string
	recorded  bool   // the operation has an exchange record
	delivered string // when its decision reached the joiner, or ""
}

// settleOpen: the decision hasn't reached the joiner, or did within the
// grace. A join with no exchange record (none is expected: link joins are
// newer than exchange records) settles only while it is undecided.
func (j joinDelivery) settleOpen(now time.Time) bool {
	if !j.recorded {
		return j.state == linkJoinPending
	}
	if j.delivered == "" {
		return true
	}
	at, err := time.Parse(time.RFC3339Nano, j.delivered)
	return err == nil && now.Sub(at) < InviteSettleGrace
}

// note marks key at destination.
func note(m map[string]map[string]bool, destination, key string) {
	if m[destination] == nil {
		m[destination] = map[string]bool{}
	}
	m[destination][key] = true
}
