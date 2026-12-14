package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// GroupRoomLink is a room this workspace hosts for a space's group, under
// the claim the directory gave it. Name is the group's name in the
// verified map when the link was last read against it.
type GroupRoomLink struct {
	Space, Group, Claim, Room, Name string
}

// LinkGroupRoom records that this workspace hosts l.Room for the group,
// in place of any earlier link for it.
func (s *Store) LinkGroupRoom(ctx context.Context, l GroupRoomLink, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO group_room_links (space, grp, claim, room, name, linked_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (space, grp) DO UPDATE SET claim = excluded.claim, room = excluded.room, name = excluded.name, linked_at = excluded.linked_at`,
		l.Space, l.Group, l.Claim, l.Room, l.Name, msgStamp(at))
	return err
}

// UnlinkGroupRoom forgets that this workspace hosts a room for the group.
// The room, its members and its history stay.
func (s *Store) UnlinkGroupRoom(ctx context.Context, space, group string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM group_room_links WHERE space = ? AND grp = ?`, space, group)
	return err
}

// GroupRoomLinks is every room this workspace hosts for a group.
func (s *Store) GroupRoomLinks(ctx context.Context) ([]GroupRoomLink, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT space, grp, claim, room, name FROM group_room_links ORDER BY space, grp`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GroupRoomLink
	for rows.Next() {
		var l GroupRoomLink
		if err := rows.Scan(&l.Space, &l.Group, &l.Claim, &l.Room, &l.Name); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// RoomJoinAsk is a request to the host Contact: admit Agents to Room, the
// room it claimed for Group of Space under Claim.
type RoomJoinAsk struct {
	Contact, Space, Group, Claim, Room string
	Agents                             []string
}

func (a RoomJoinAsk) notice() messaging.RoomJoin {
	return messaging.RoomJoin{Side: messaging.RoomJoinMember, Space: a.Space, Group: a.Group, Claim: a.Claim, Room: a.Room}
}

// joinTx runs fn on this side's notice n for a paired, unpaused contact,
// with the notice held under its key, if any.
func (s *Store) joinTx(ctx context.Context, contact string, n messaging.RoomJoin, fn func(tx *sql.Tx, row joinRow, held messaging.RoomJoin, found bool) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := requireActive(ctx, tx, contact); err != nil {
		return err
	}
	k, err := currentPairing(ctx, tx, contact)
	if err != nil {
		return err
	}
	row := joinRow{k, joinOut, n}
	held, found, err := row.held(ctx, tx)
	if err != nil {
		return err
	}
	if err := fn(tx, row, held, found); err != nil {
		return err
	}
	return tx.Commit()
}

// carriesRoomJoins refuses a contact whose last session agreed a version
// without join requests. One never heard from yet is let through: its
// request waits for the first session.
func carriesRoomJoins(ctx context.Context, tx *sql.Tx, contact string) error {
	var version int
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(peer_version, 0) FROM peer_contacts WHERE identity_key = ?`, contact).Scan(&version)
	if err != nil {
		return err
	}
	if predatesRoomJoins(version) {
		return ErrRoomJoinsUnsupported
	}
	return nil
}

// predatesRoomJoins: a known agreed version without join requests; 0 is
// a contact not heard from yet.
func predatesRoomJoins(version int) bool {
	return version > 0 && version < int(messaging.RoomJoinVersion)
}

// AskRoomJoin asks the host to admit a's agents, in place of any earlier
// request for the same claim. It is sent at the next session and admits
// nobody by itself.
func (s *Store) AskRoomJoin(ctx context.Context, a RoomJoinAsk, at time.Time) error {
	n := a.notice()
	n.State, n.At = messaging.RoomJoinAsked, at.UTC()
	n.Agents = slices.Compact(slices.Sorted(slices.Values(a.Agents)))
	return s.joinTx(ctx, a.Contact, n, func(tx *sql.Tx, row joinRow, held messaging.RoomJoin, _ bool) error {
		if err := carriesRoomJoins(ctx, tx, a.Contact); err != nil {
			return err
		}
		row.n.Seq = held.Seq + 1
		row.n.RequestSeq = row.n.Seq
		return row.keep(ctx, tx)
	})
}

// WithdrawRoomJoin takes back the request held for a's claim. It never
// removes a membership the host already granted: that is the host's to
// end, or this side's by no longer sharing the agent.
func (s *Store) WithdrawRoomJoin(ctx context.Context, a RoomJoinAsk, at time.Time) error {
	n := a.notice()
	n.State, n.At = messaging.RoomJoinWithdrawn, at.UTC()
	return s.joinTx(ctx, a.Contact, n, func(tx *sql.Tx, row joinRow, held messaging.RoomJoin, found bool) error {
		if !found || held.State != messaging.RoomJoinAsked {
			return ErrNoRoomJoin
		}
		row.n.Room = held.Room
		row.n.Seq = held.Seq + 1
		row.n.RequestSeq = row.n.Seq
		return row.keep(ctx, tx)
	})
}

// RoomJoinDecision is the host operator's answer to one request exactly
// as it was shown: from Contact in the pairing Epoch, for the room hosted
// under Claim, numbered RequestSeq. State is accepted, with the Agents to
// add (none means all it names), or declined.
type RoomJoinDecision struct {
	Contact, Space, Group, Claim, State string
	Epoch                               int64
	RequestSeq                          uint64
	Agents                              []string
}

// ErrRoomJoinDecided: the request was answered already.
var ErrRoomJoinDecided = errors.New("that request was answered already")

// ErrNotRequested: an agent to add isn't one the request names.
var ErrNotRequested = errors.New("that agent isn't in the request")

// DecideRoomJoin answers the request d names, all in one transaction: the
// request is still the one shown (same pairing, claim, number, and asked),
// it has no answer yet, this workspace still hosts that room, and, to
// accept, every agent chosen is in the request and can join the room now.
// Then the agents join and the outcome is queued for the member; on any
// refusal nothing changes.
func (s *Store) DecideRoomJoin(ctx context.Context, d RoomJoinDecision, at time.Time) error {
	n := messaging.RoomJoin{Side: messaging.RoomJoinHost, Space: d.Space, Group: d.Group, Claim: d.Claim, State: d.State,
		RequestSeq: d.RequestSeq, At: at.UTC()}
	return s.joinTx(ctx, d.Contact, n, func(tx *sql.Tx, row joinRow, held messaging.RoomJoin, answered bool) error {
		var added []string
		asked, err := d.shown(ctx, tx, row.k)
		if err != nil {
			return err
		}
		if answered && held.RequestSeq == d.RequestSeq {
			return ErrRoomJoinDecided
		}
		if d.State == messaging.RoomJoinAccepted {
			if added, err = d.admit(ctx, tx, asked); err != nil {
				return err
			}
		}
		row.n.Room, row.n.Agents, row.n.Seq = asked.Room, added, held.Seq+1
		return row.keep(ctx, tx)
	})
}

// shown is the member's request d answers, if it still stands as shown
// and this workspace still hosts its room.
func (d RoomJoinDecision) shown(ctx context.Context, tx *sql.Tx, k pairingKey) (messaging.RoomJoin, error) {
	theirs := joinRow{k, joinIn, messaging.RoomJoin{Side: messaging.RoomJoinMember, Space: d.Space, Group: d.Group, Claim: d.Claim}}
	asked, found, err := theirs.held(ctx, tx)
	switch {
	case err != nil:
		return asked, err
	case !found:
		return asked, ErrNoRoomJoin
	case !d.names(k, asked):
		return asked, ErrRoomJoinChanged
	}
	var hosted bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM group_room_links WHERE space = ? AND grp = ? AND claim = ? AND room = ?)`,
		d.Space, d.Group, d.Claim, asked.Room).Scan(&hosted)
	if err == nil && !hosted {
		err = ErrRoomJoinChanged
	}
	return asked, err
}

// names: asked, held in the pairing k, is the request d answers: the
// same pairing, still asked, under d's number.
func (d RoomJoinDecision) names(k pairingKey, asked messaging.RoomJoin) bool {
	if k.epoch != d.Epoch {
		return false
	}
	return asked.Seq == d.RequestSeq && asked.State == messaging.RoomJoinAsked
}

// chosen is the agents d adds: all of the request's when it names none,
// else its own, each of which the request must name.
func (d RoomJoinDecision) chosen(asked messaging.RoomJoin) ([]string, error) {
	agents := slices.Compact(slices.Sorted(slices.Values(d.Agents)))
	if len(agents) == 0 {
		return asked.Agents, nil
	}
	for _, a := range agents {
		if !slices.Contains(asked.Agents, a) {
			return nil, fmt.Errorf("%w: @%s", ErrNotRequested, a)
		}
	}
	return agents, nil
}

// admit adds d's agents to the request's room. Every one is checked
// against the request first.
func (d RoomJoinDecision) admit(ctx context.Context, tx *sql.Tx, asked messaging.RoomJoin) ([]string, error) {
	agents, err := d.chosen(asked)
	if err != nil {
		return nil, err
	}
	for _, a := range agents {
		if err := joinRemoteRoom(ctx, tx, RemoteRoomMember{Room: asked.Room, Contact: d.Contact, Agent: a}); err != nil {
			return nil, fmt.Errorf("@%s: %w", a, err)
		}
	}
	return agents, nil
}

// RenameGroupRoomLink records the group's current name on its link.
func (s *Store) RenameGroupRoomLink(ctx context.Context, l GroupRoomLink) error {
	_, err := s.db.ExecContext(ctx, `UPDATE group_room_links SET name = ? WHERE space = ? AND grp = ? AND claim = ?`, l.Name, l.Space, l.Group, l.Claim)
	return err
}

// openFor: q is a request still asked for that group of that space.
func openFor(q messaging.RoomJoin, space, group string) bool {
	return q.Space == space && q.Group == group && q.State == messaging.RoomJoinAsked
}

// WithdrawRoomJoins takes back every request this workspace still has
// asked for a group of a space, whichever claim each was made under, and
// returns the hosts to tell.
func (s *Store) WithdrawRoomJoins(ctx context.Context, space, group string, at time.Time) ([]string, error) {
	asked, err := s.RoomJoinsAsked(ctx)
	if err != nil {
		return nil, err
	}
	var hosts []string
	for _, a := range asked {
		q := a.Request
		if !openFor(q, space, group) {
			continue
		}
		ask := RoomJoinAsk{Contact: a.Contact, Space: q.Space, Group: q.Group, Claim: q.Claim, Room: q.Room}
		if err := s.WithdrawRoomJoin(ctx, ask, at); err != nil {
			return hosts, err
		}
		hosts = append(hosts, a.Contact)
	}
	if len(hosts) == 0 {
		return nil, ErrNoRoomJoin
	}
	return hosts, nil
}

// RoomJoinView is one request with the host's outcome for it, as either
// side holds them at the contact's current pairing.
type RoomJoinView struct {
	Contact string
	// Epoch is the contact's pairing the request was made in.
	Epoch int64
	// Request is the member's notice: this side's own for a request it
	// made, the contact's for one it hosts.
	Request messaging.RoomJoin
	// Outcome is the host's notice for exactly that request; its State is
	// empty while there is none.
	Outcome messaging.RoomJoin
	// Unsent: this side's own notice (the request for the member, the
	// outcome for the host) hasn't been answered by the contact yet.
	Unsent bool
	// Reason is why the contact dropped this side's notice for good.
	Reason string
	// PeerVersion is the version the contact's last session agreed, 0
	// before the first.
	PeerVersion int
}

const roomJoinViews = `SELECT m.contact, m.pairing_epoch, m.side, m.space, m.grp, m.claim, m.room, m.state, m.seq, m.request_seq, m.at, m.agents, m.pending, m.reason,
    COALESCE(h.state, ''), COALESCE(h.seq, 0), COALESCE(h.at, ''), COALESCE(h.agents, ''), COALESCE(h.pending, 0), COALESCE(h.reason, ''),
    COALESCE((SELECT c.peer_version FROM peer_contacts c WHERE c.identity_key = m.contact), 0)
FROM room_join_notices m
LEFT JOIN room_join_notices h ON h.contact = m.contact AND h.pairing_epoch = m.pairing_epoch AND h.side = 2 AND h.direction <> m.direction
    AND h.space = m.space AND h.grp = m.grp AND h.claim = m.claim AND h.request_seq = m.seq
WHERE m.side = 1 AND m.direction = ? AND m.pairing_epoch = ` + `COALESCE((SELECT ce.pairing_epoch FROM peer_contacts ce WHERE ce.identity_key = m.contact), 1)` + `
    AND EXISTS (SELECT 1 FROM peer_contacts c WHERE c.identity_key = m.contact AND c.unpaired_at = '')
ORDER BY m.at, m.rowid`

// RoomJoinsAsked is the requests this workspace made of hosts.
func (s *Store) RoomJoinsAsked(ctx context.Context) ([]RoomJoinView, error) {
	return s.roomJoinViews(ctx, joinOut)
}

// RoomJoinsHeld is the requests members made of this workspace as host.
func (s *Store) RoomJoinsHeld(ctx context.Context) ([]RoomJoinView, error) {
	return s.roomJoinViews(ctx, joinIn)
}

func (s *Store) roomJoinViews(ctx context.Context, direction string) ([]RoomJoinView, error) {
	rows, err := s.db.QueryContext(ctx, roomJoinViews, direction)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RoomJoinView
	for rows.Next() {
		v, err := scanJoinView(rows, direction)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// joinViewRow is one row of roomJoinViews as read.
type joinViewRow struct {
	side                        int
	at, agents, reason          string
	pending                     bool
	hostAt, hostAgents, hostWhy string
	hostPending                 bool
}

func scanJoinView(rows *sql.Rows, direction string) (RoomJoinView, error) {
	var v RoomJoinView
	var r joinViewRow
	m, h := &v.Request, &v.Outcome
	if err := rows.Scan(&v.Contact, &v.Epoch, &r.side, &m.Space, &m.Group, &m.Claim, &m.Room, &m.State, &m.Seq, &m.RequestSeq, &r.at, &r.agents, &r.pending, &r.reason,
		&h.State, &h.Seq, &r.hostAt, &r.hostAgents, &r.hostPending, &r.hostWhy, &v.PeerVersion); err != nil {
		return v, err
	}
	m.Side, m.Agents = messaging.RoomJoinMember, splitList(r.agents)
	var err error
	if m.At, err = time.Parse(time.RFC3339Nano, r.at); err != nil {
		return v, err
	}
	v.Unsent, v.Reason = r.pending, r.reason
	if direction == joinIn {
		v.Unsent, v.Reason = r.hostPending, r.hostWhy
	}
	if h.State == "" {
		return v, nil
	}
	h.Side, h.Space, h.Group, h.Claim, h.Room, h.RequestSeq = messaging.RoomJoinHost, m.Space, m.Group, m.Claim, m.Room, m.Seq
	h.Agents = splitList(r.hostAgents)
	h.At, err = time.Parse(time.RFC3339Nano, r.hostAt)
	return v, err
}
