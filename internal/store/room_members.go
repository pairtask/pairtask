package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// Membership in a room across workspaces (#663). A room's host tells each
// paired workspace in it its whole membership there; that workspace keeps
// what it was told, so the room is a room on its side too, from the
// moment it is added, before any post.
//
// The host side ('room_member_states') holds, per (contact, room), the
// state last computed and the revision the contact answered. The state is
// recomputed from the room's members at every session, so whatever
// changed it (an add or removal here, a leave from there, the room's
// deletion) is told without a hook of its own, and a room that never had
// a post is told on the first session after the upgrade. The revision
// only grows, also across a delete and a re-create, so an older state
// never replaces a newer one there. A state is sent until answered at the
// contact's current pairing. Nobody-in is sent only to a pairing that may
// hold someone-in: one a state with someone in was handed to, answered or
// not (the answer can be lost after the contact kept it), or one whose
// person was added to the room before this side told states (its copies
// opened the room there).
//
// The member side ('hosted_room_members') keeps the newest revision per
// (contact, pairing, room): its person's generation and its agents. The
// person's part also opens and closes its presence, as copies do, so a
// copy that arrives late never reopens a room the state closed.
const roomMembersSchema = `
CREATE TABLE IF NOT EXISTS room_member_states (
    contact     TEXT NOT NULL,
    room        TEXT NOT NULL,
    rev         INTEGER NOT NULL,
    person      INTEGER NOT NULL DEFAULT 0,
    agents      TEXT NOT NULL DEFAULT '',
    at          TEXT NOT NULL,
    acked_rev   INTEGER NOT NULL DEFAULT 0,
    acked_epoch INTEGER NOT NULL DEFAULT 0,
    sent_epoch  INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (contact, room)
);
CREATE TABLE IF NOT EXISTS hosted_room_members (
    contact       TEXT NOT NULL,
    pairing_epoch INTEGER NOT NULL,
    room          TEXT NOT NULL,
    rev           INTEGER NOT NULL,
    person        INTEGER NOT NULL DEFAULT 0,
    agents        TEXT NOT NULL DEFAULT '',
    at            TEXT NOT NULL,
    PRIMARY KEY (contact, pairing_epoch, room)
);
`

// memberSeparator parts agents in a stored state, as on the wire.
const memberSeparator = "\n"

// KeepsRoomMembers: this store keeps membership states, so its sessions
// speak messaging.RoomMemberVersion.
func (p *PeerMessages) KeepsRoomMembers() bool { return true }

// memberState is one workspace's membership in a room: its person's
// generation, 0 for none, and its agents, sorted.
type memberState struct {
	person uint64
	agents []string
}

func (s memberState) out() bool { return s.person == 0 && len(s.agents) == 0 }

func (s memberState) same(o memberState) bool {
	return s.person == o.person && slices.Equal(s.agents, o.agents)
}

func joinAgents(agents []string) string { return strings.Join(agents, memberSeparator) }

func splitAgents(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(text, memberSeparator)
}

// desiredMembers is the contact's membership in every room here now, at
// its current pairing.
func desiredMembers(ctx context.Context, tx *sql.Tx, k pairingKey) (map[string]memberState, error) {
	rows, err := tx.QueryContext(ctx, `SELECT room_id, agent_id, member_gen FROM room_remote_members
WHERE contact = ? AND pairing_epoch = ? ORDER BY room_id, agent_id`, k.contact, k.epoch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]memberState{}
	for rows.Next() {
		var room, agent string
		var gen int64
		if err := rows.Scan(&room, &agent, &gen); err != nil {
			return nil, err
		}
		s := out[room]
		if agent == "" {
			s.person = uint64(gen)
		} else {
			s.agents = append(s.agents, agent)
		}
		out[room] = s
	}
	return out, rows.Err()
}

// sentState is a room's row on the host side.
type sentState struct {
	memberState
	rev, acked            uint64
	ackedEpoch, sentEpoch int64
	at                    string
}

// pending: the contact's current pairing still has to be told this state.
func (s sentState) pending(epoch int64) bool {
	if s.out() {
		return s.exposed(epoch) && s.acked < s.rev
	}
	return s.ackedEpoch != epoch || s.acked < s.rev
}

// exposed: the pairing may hold someone-in for the room.
func (s sentState) exposed(epoch int64) bool {
	return s.sentEpoch == epoch || s.ackedEpoch == epoch
}

func sentStates(ctx context.Context, tx *sql.Tx, contact string) (map[string]sentState, error) {
	rows, err := tx.QueryContext(ctx, `SELECT room, rev, person, agents, at, acked_rev, acked_epoch, sent_epoch FROM room_member_states WHERE contact = ?`, contact)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]sentState{}
	for rows.Next() {
		var room, agents string
		var s sentState
		var rev, person, acked int64
		if err := rows.Scan(&room, &rev, &person, &agents, &s.at, &acked, &s.ackedEpoch, &s.sentEpoch); err != nil {
			return nil, err
		}
		s.rev, s.person, s.agents, s.acked = uint64(rev), uint64(person), splitAgents(agents), uint64(acked)
		out[room] = s
	}
	return out, rows.Err()
}

// change is one room's reconciliation: as last told, and as it is now.
type change struct {
	room   string
	held   sentState
	have   bool
	want   memberState
	opened bool // the pairing's person was added to the room before states were told
	now    time.Time
}

// unchanged: the state told is the state now.
func (c change) unchanged() bool { return c.have && c.held.same(c.want) }

// never: as far as this side can tell, the contact was never in the room.
func (c change) never() bool {
	if c.have || c.opened {
		return false
	}
	return c.want.out()
}

// next is the row the change leads to, under the next revision.
func (c change) next(k pairingKey) sentState {
	s := sentState{memberState: c.want, rev: c.held.rev + 1, acked: c.held.acked, ackedEpoch: c.held.ackedEpoch, sentEpoch: c.held.sentEpoch, at: stamp(c.now)}
	if c.opened && !c.have {
		s.sentEpoch = k.epoch // its copies may have opened the room there
	}
	return s
}

// reconcile brings the host side's row for room to want, under a new
// revision when it changed. A room the contact was never in, as far as
// this side can tell, gets no row.
func reconcile(ctx context.Context, tx *sql.Tx, k pairingKey, c change) (sentState, bool, error) {
	if c.unchanged() {
		return c.held, true, nil
	}
	if c.never() {
		return sentState{}, false, nil
	}
	if c.want.out() {
		if err := unansweredRoomClaims(ctx, tx, k.contact, c.room); err != nil {
			return sentState{}, false, err
		}
	}
	next := c.next(k)
	_, err := tx.ExecContext(ctx, `INSERT INTO room_member_states (contact, room, rev, person, agents, at, sent_epoch) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (contact, room) DO UPDATE SET rev = excluded.rev, person = excluded.person, agents = excluded.agents, at = excluded.at,
    sent_epoch = MAX(room_member_states.sent_epoch, excluded.sent_epoch)`,
		k.contact, c.room, int64(next.rev), int64(c.want.person), joinAgents(c.want.agents), next.at, next.sentEpoch)
	return next, true, err
}

// handOut marks a state with someone in as handed to the contact's
// current pairing, before it is sent: from then on, nobody-in is owed
// there, whether or not its answer comes back.
func handOut(ctx context.Context, tx *sql.Tx, k pairingKey, room string) error {
	_, err := tx.ExecContext(ctx, `UPDATE room_member_states SET sent_epoch = ? WHERE contact = ? AND room = ?`, k.epoch, k.contact, room)
	return err
}

// openedRooms are the rooms the contact's person was added to at its
// current pairing: before states were told, its copies opened them there.
func openedRooms(ctx context.Context, tx *sql.Tx, k pairingKey) (map[string]bool, error) {
	rooms, err := queryStrings(ctx, tx, `SELECT room FROM room_person_gens WHERE contact = ? AND pairing_epoch = ?`, k.contact, k.epoch)
	out := map[string]bool{}
	for _, r := range rooms {
		out[r] = true
	}
	return out, err
}

// PendingRoomMembers reconciles the contact's states with the rooms here
// and returns up to max it still has to be told, by room.
func (p *PeerMessages) PendingRoomMembers(ctx context.Context, contact string, max int) ([]messaging.RoomMember, error) {
	var out []messaging.RoomMember
	err := p.inTx(ctx, contact, func(tx *sql.Tx) error {
		k, err := currentPairing(ctx, tx, contact)
		if err != nil {
			return err
		}
		want, err := desiredMembers(ctx, tx, k)
		if err != nil {
			return err
		}
		held, err := sentStates(ctx, tx, contact)
		if err != nil {
			return err
		}
		opened, err := openedRooms(ctx, tx, k)
		if err != nil {
			return err
		}
		run := pendingRun{tx: tx, k: k, max: max}
		out, err = run.states(ctx, stateSets{want, held, opened})
		return err
	})
	return out, err
}

// stateSets are the contact's memberships as they are and as last told,
// and the rooms its person was ever added to at this pairing.
type stateSets struct {
	want   map[string]memberState
	held   map[string]sentState
	opened map[string]bool
}

// rooms are the rooms any set names, sorted.
func (s stateSets) rooms() []string {
	rooms := make([]string, 0, len(s.want)+len(s.held)+len(s.opened))
	for r := range s.want {
		rooms = append(rooms, r)
	}
	for r := range s.held {
		rooms = append(rooms, r)
	}
	for r := range s.opened {
		rooms = append(rooms, r)
	}
	slices.Sort(rooms)
	return slices.Compact(rooms)
}

func (s stateSets) change(room string, now time.Time) change {
	held, have := s.held[room]
	return change{room: room, held: held, have: have, want: s.want[room], opened: s.opened[room], now: now}
}

// pendingRun is one PendingRoomMembers: the transaction, the contact at
// its pairing, and how many states it may return.
type pendingRun struct {
	tx  *sql.Tx
	k   pairingKey
	max int
	out []messaging.RoomMember
}

// states reconciles every room and returns the states still owed.
func (r *pendingRun) states(ctx context.Context, sets stateSets) ([]messaging.RoomMember, error) {
	now := time.Now()
	for _, room := range sets.rooms() {
		s, kept, err := reconcile(ctx, r.tx, r.k, sets.change(room, now))
		if err != nil {
			return nil, err
		}
		if kept {
			err = r.offer(ctx, room, s)
		}
		if err != nil {
			return nil, err
		}
	}
	return r.out, nil
}

// offer adds the room's state when it is owed and there is room for it,
// marking a state with someone in as handed out first.
func (r *pendingRun) offer(ctx context.Context, room string, s sentState) error {
	if !s.pending(r.k.epoch) || len(r.out) >= r.max {
		return nil
	}
	if !s.out() {
		if err := handOut(ctx, r.tx, r.k, room); err != nil {
			return err
		}
	}
	r.out = append(r.out, s.message(room))
	return nil
}

// message is the state as it is sent.
func (s sentState) message(room string) messaging.RoomMember {
	at, _ := time.Parse(time.RFC3339Nano, s.at)
	return messaging.RoomMember{Room: room, Rev: s.rev, Person: s.person, Agents: s.agents, At: at}
}

// SettleRoomMember records the contact's answer: it holds that revision,
// or a later one, at its current pairing.
func (p *PeerMessages) SettleRoomMember(ctx context.Context, contact string, r messaging.RoomMemberReply) error {
	return p.inTx(ctx, contact, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE room_member_states SET acked_rev = MAX(acked_rev, ?2), acked_epoch = `+currentEpochOf1+`
WHERE contact = ?1 AND room = ?3 AND rev >= ?2`, contact, int64(r.Rev), r.Room)
		return err
	})
}

// ReceiveRoomMember keeps the contact's state for one of its rooms, when
// it is newer than the one held, and opens or closes this side's person's
// presence there with it.
func (p *PeerMessages) ReceiveRoomMember(ctx context.Context, contact string, m messaging.RoomMember, at time.Time) (string, error) {
	var reason string
	err := p.inTx(ctx, contact, func(tx *sql.Tx) error {
		k, err := currentPairing(ctx, tx, contact)
		if err != nil {
			return err
		}
		h := hostedRoom{k, m.Room}
		held, err := heldRev(ctx, tx, h)
		switch {
		case err != nil:
			return err
		case m.Rev < held:
			reason = messaging.RoomMemberStale
			return nil
		case m.Rev == held:
			return nil // told again: kept already
		}
		return takeMemberState(ctx, tx, memberArrival{h, m, at})
	})
	return reason, err
}

// takeMemberState replaces the state held with a newer one, and what
// follows from it: the notices, the claims told, the person's presence.
func takeMemberState(ctx context.Context, tx *sql.Tx, a memberArrival) error {
	if err := noticeRoomLost(ctx, tx, a); err != nil {
		return err
	}
	if err := keepMemberState(ctx, tx, a); err != nil {
		return err
	}
	if a.m.Out() {
		if err := forgetToldClaims(ctx, tx, a.h); err != nil {
			return err
		}
	}
	return applyPersonState(ctx, tx, personCopy{a.h, a.m.Person, a.at})
}

func heldRev(ctx context.Context, tx *sql.Tx, h hostedRoom) (uint64, error) {
	var rev int64
	err := tx.QueryRowContext(ctx, `SELECT rev FROM hosted_room_members WHERE contact = ? AND pairing_epoch = ? AND room = ?`,
		h.contact, h.epoch, h.room).Scan(&rev)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return uint64(rev), err
}

// memberArrival is a state the contact told, for one of its rooms, and
// when it arrived.
type memberArrival struct {
	h  hostedRoom
	m  messaging.RoomMember
	at time.Time
}

func keepMemberState(ctx context.Context, tx *sql.Tx, a memberArrival) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO hosted_room_members (contact, pairing_epoch, room, rev, person, agents, at) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (contact, pairing_epoch, room) DO UPDATE SET rev = excluded.rev, person = excluded.person, agents = excluded.agents, at = excluded.at`,
		a.h.contact, a.h.epoch, a.h.room, int64(a.m.Rev), int64(a.m.Person), joinAgents(a.m.Agents), stamp(a.at))
	return err
}

// applyPersonState opens the person's presence under the generation the
// host names, as a copy for it would, or closes an open one when the
// host names none (gen 0): removed there, or the room is gone.
func applyPersonState(ctx context.Context, tx *sql.Tx, c personCopy) error {
	if c.gen != 0 {
		_, err := notePersonCopy(ctx, tx, c)
		return err
	}
	p, err := readPresence(ctx, tx, c.hostedRoom)
	if err != nil || !p.open() {
		return err
	}
	_, err = leavePresence(ctx, tx, presenceLeave{c.hostedRoom, 0, c.at})
	return err
}

// dropRoomMemberStates ends what a contact told this side of its rooms,
// with its pairing; and what this side told it, so a new pairing is told
// afresh.
func dropRoomMemberStates(ctx context.Context, tx execer, contact string) error {
	for _, table := range []string{"hosted_room_members", "room_claims_told"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE contact = ?`, contact); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE room_member_states SET acked_rev = 0, acked_epoch = 0, sent_epoch = 0 WHERE contact = ?`, contact)
	return err
}

// dropRoomTies ends the contact's leaves and membership states, in the
// transaction that ends or replaces its pairing.
func dropRoomTies(ctx context.Context, tx execer, contact string) error {
	if err := dropRoomMemberStates(ctx, tx, contact); err != nil { // #663
		return err
	}
	return dropRoomLeaves(ctx, tx, contact) // #643
}

// RoomMemberContacts are the paired workspaces that are, or were told
// they are, in room here: the ones to tell after it changes.
func (s *Store) RoomMemberContacts(ctx context.Context, room string) ([]string, error) {
	return queryStrings(ctx, s.db, `SELECT contact FROM room_remote_members WHERE room_id = ?1
UNION SELECT contact FROM room_member_states WHERE room = ?1 AND (person != 0 OR agents != '') ORDER BY 1`, room)
}

// AgentHostedRoom is a room a paired workspace hosts that one of this
// side's agents is in, as that workspace told it.
type AgentHostedRoom struct {
	Room, Contact, Label string
}

// AgentHostedRooms are the rooms paired workspaces host that agent is in,
// at each one's current pairing, by room and host.
func (s *Store) AgentHostedRooms(ctx context.Context, agent string) ([]AgentHostedRoom, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT h.room, h.contact, COALESCE(NULLIF(c.local_name, ''), c.name), h.agents FROM hosted_room_members h
JOIN peer_contacts c ON c.identity_key = h.contact AND c.pairing_epoch = h.pairing_epoch AND c.unpaired_at = '' AND c.peer_state != 'unpaired'
WHERE h.agents != '' ORDER BY h.room, h.contact`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentHostedRoom
	for rows.Next() {
		var r AgentHostedRoom
		var agents string
		if err := rows.Scan(&r.Room, &r.Contact, &r.Label, &agents); err != nil {
			return nil, err
		}
		if slices.Contains(splitAgents(agents), agent) {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}
