package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// People in rooms (#643). A host adds a paired workspace's person to a
// room apart from its agents: a room_remote_members row with no agent,
// numbered with a membership generation. room_person_gens keeps the
// highest generation each (contact, pairing, room) reached, outside the
// membership, so a removal, a room deleted and made again, or an add
// after a leave never reuses a number. On the person's side,
// remote_room_presence keeps the highest generation its copies came under
// and the one it left at: a copy at or below that never reopens it, and
// only an open presence can post or leave.
const roomPeopleSchema = `
CREATE TABLE IF NOT EXISTS room_person_gens (
    contact       TEXT NOT NULL,
    pairing_epoch INTEGER NOT NULL,
    room          TEXT NOT NULL,
    gen           INTEGER NOT NULL,
    PRIMARY KEY (contact, pairing_epoch, room)
);
CREATE TABLE IF NOT EXISTS remote_room_presence (
    contact       TEXT NOT NULL,
    pairing_epoch INTEGER NOT NULL,
    room          TEXT NOT NULL,
    gen           INTEGER NOT NULL,
    left_gen      INTEGER NOT NULL DEFAULT 0,
    since         TEXT NOT NULL,
    left_at       TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (contact, pairing_epoch, room)
);
`

// The person columns of the room tables (#643): 0 for none.
var roomPeopleColumns = []struct{ table, column, decl string }{
	// A person member's generation; 0 on an agent's row.
	{"room_remote_members", "member_gen", "INTEGER NOT NULL DEFAULT 0"},
	// A copy for the workspace's person, by generation; whether its
	// relayed author is a person.
	{"room_copies_pending", "to_person", "INTEGER NOT NULL DEFAULT 0"},
	{"room_copies_pending", "author_person", "INTEGER NOT NULL DEFAULT 0"},
	// A tag for the receiving workspace's person (peer v24).
	{"room_copies_pending", "person_tagged", "INTEGER NOT NULL DEFAULT 0"},
	{"peer_message_rooms", "person_tagged", "INTEGER NOT NULL DEFAULT 0"},
	// The generation this side's person was added under and hasn't seen; 0
	// once seen, and for every membership from before this was kept.
	{"remote_room_presence", "new_gen", "INTEGER NOT NULL DEFAULT 0"},
	// A message's person flags as it travelled: a copy for the person, the
	// person's own post, each by generation, and a person author.
	{"peer_message_rooms", "person_to", "INTEGER NOT NULL DEFAULT 0"},
	{"peer_message_rooms", "person_post", "INTEGER NOT NULL DEFAULT 0"},
	{"peer_message_rooms", "author_person", "INTEGER NOT NULL DEFAULT 0"},
	// A person's leave, by the generation it leaves; 0 for an agent's.
	{"room_leaves", "person", "INTEGER NOT NULL DEFAULT 0"},
	// The host's membership state held here when it applied a leave: the
	// agent is out until a newer one arrives. 0 for a leave it didn't apply.
	{"room_leaves", "settled_rev", "INTEGER NOT NULL DEFAULT 0"},
	// A message to the operator beside the agents in to_agents (#663,
	// peer v20): 1 when it is, 0 otherwise.
	{"peer_messages", "to_operator", "INTEGER NOT NULL DEFAULT 0"},
}

// KeepsRoomPeople: this store keeps people in rooms, so its sessions
// speak messaging.RoomPersonVersion.
func (p *PeerMessages) KeepsRoomPeople() bool { return true }

// ErrRoomPeopleUnsupported: the contact's last session agreed a version
// without people in rooms.
var ErrRoomPeopleUnsupported = errors.New("that workspace runs an older Pairtask without people in rooms; it needs to upgrade first")

// ErrNotInHostedRoom: this workspace's person isn't in that room of the
// contact's, as far as its copies say, or left it.
var ErrNotInHostedRoom = errors.New("you aren't in that room: its host hasn't added you, or you left")

// ErrNotFromRoom: the message a room post answers isn't a copy from that
// room of that workspace's.
var ErrNotFromRoom = errors.New("that message isn't from this room")

// dropRoomPeople ends a contact's person generations and presence, in
// the transaction that ends or replaces its pairing.
func dropRoomPeople(ctx context.Context, tx execer, contact string) error {
	for _, table := range []string{"room_person_gens", "remote_room_presence"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE contact = ?`, contact); err != nil {
			return err
		}
	}
	return nil
}

// AddRoomPerson adds the contact's person to room, creating the room if
// needed, under the next generation. A person already in it stays as it
// is, generation included.
func (s *Store) AddRoomPerson(ctx context.Context, room, contact string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	h, err := personHost(ctx, tx, room, contact)
	if err != nil {
		return err
	}
	if gen, err := memberGen(ctx, tx, h); err != nil || gen != 0 {
		return err
	}
	if err := addPersonMember(ctx, tx, h); err != nil {
		return err
	}
	return tx.Commit()
}

// personHost is the room here a contact's person can be added to: the
// contact active, at a version with people in rooms, in its current
// pairing.
func personHost(ctx context.Context, tx *sql.Tx, room, contact string) (hostedRoom, error) {
	if err := requireActive(ctx, tx, contact); err != nil {
		return hostedRoom{}, err
	}
	if err := requirePeopleVersion(ctx, tx, contact); err != nil {
		return hostedRoom{}, err
	}
	k, err := currentPairing(ctx, tx, contact)
	return hostedRoom{k, room}, err
}

// addPersonMember makes the person a member under the next generation,
// creating the room if needed.
func addPersonMember(ctx context.Context, tx *sql.Tx, h hostedRoom) error {
	gen, err := nextPersonGen(ctx, tx, h)
	if err != nil {
		return err
	}
	now := stamp(time.Now())
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO rooms (id, created_at) VALUES (?, ?)`, h.room, now); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO room_remote_members (room_id, contact, agent_id, pairing_epoch, joined_at, member_gen)
VALUES (?, ?, '', ?, ?, ?)
ON CONFLICT (room_id, contact, agent_id) DO UPDATE SET pairing_epoch = excluded.pairing_epoch, joined_at = excluded.joined_at,
    member_gen = excluded.member_gen`, h.room, h.contact, h.epoch, now, gen)
	return err
}

// hostedRoom is a room in a pairing: here, a room this side hosts that
// the contact's person is in; on the person's side, the contact's room.
type hostedRoom struct {
	pairingKey
	room string
}

// RemoveRoomPerson takes the contact's person out of room; copies already
// staged for it go only while it is still in at their generation.
func (s *Store) RemoveRoomPerson(ctx context.Context, room, contact string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM room_remote_members WHERE room_id = ? AND contact = ? AND agent_id = ''`, room, contact)
	return err
}

// requirePeopleVersion refuses a contact whose last session agreed a
// version without people in rooms; one not heard from yet is let through,
// and gets no copy before a session that carries them.
func requirePeopleVersion(ctx context.Context, tx rowQuerier, contact string) error {
	var v sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT peer_version FROM peer_contacts WHERE identity_key = ?`, contact).Scan(&v); err != nil {
		return err
	}
	if predates(v, messaging.RoomPersonVersion) {
		return ErrRoomPeopleUnsupported
	}
	return nil
}

// predates: a known version older than version.
func predates(v sql.NullInt64, version byte) bool {
	known := v.Valid && v.Int64 > 0
	return known && v.Int64 < int64(version)
}

// memberGen is the person's current generation in room, 0 when it isn't
// in it at this pairing.
func memberGen(ctx context.Context, q rowQuerier, h hostedRoom) (uint64, error) {
	var gen uint64
	err := q.QueryRowContext(ctx, `SELECT r.member_gen FROM room_remote_members r `+currentMemberJoin+`
WHERE r.room_id = ? AND r.contact = ? AND r.agent_id = '' AND r.pairing_epoch = ?`, h.room, h.contact, h.epoch).Scan(&gen)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return gen, err
}

// nextPersonGen raises the (contact, pairing, room) high-water mark by
// one and answers it.
func nextPersonGen(ctx context.Context, tx *sql.Tx, h hostedRoom) (uint64, error) {
	var gen uint64
	err := tx.QueryRowContext(ctx, `INSERT INTO room_person_gens (contact, pairing_epoch, room, gen) VALUES (?, ?, ?, 1)
ON CONFLICT (contact, pairing_epoch, room) DO UPDATE SET gen = room_person_gens.gen + 1 RETURNING gen`, h.contact, h.epoch, h.room).Scan(&gen)
	return gen, err
}

// personMember is a paired workspace's person in a room here.
type personMember struct {
	contact, workspace string
	gen                uint64
}

// roomPersons are the room's current person members, by contact.
func roomPersons(ctx context.Context, q rowsQuerier, room string) (map[string]personMember, error) {
	rows, err := q.QueryContext(ctx, `SELECT r.contact, COALESCE(NULLIF(c.local_name, ''), c.name), r.member_gen FROM room_remote_members r `+currentMemberJoin+`
WHERE r.room_id = ? AND r.agent_id = '' AND r.member_gen > 0`, room)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]personMember{}
	for rows.Next() {
		var m personMember
		if err := rows.Scan(&m.contact, &m.workspace, &m.gen); err != nil {
			return nil, err
		}
		out[m.contact] = m
	}
	return out, rows.Err()
}

// personPostRefuses: the contact's person isn't in m's room here at the
// generation the post names.
func personPostRefuses(ctx context.Context, tx *sql.Tx, contact string, m messaging.Message) (bool, error) {
	k, err := currentPairing(ctx, tx, contact)
	if err != nil {
		return false, err
	}
	gen, err := memberGen(ctx, tx, hostedRoom{k, m.Room})
	return gen == 0 || gen != m.Person.Gen, err
}

// presence is this workspace's person in a room the contact hosts.
type presence struct {
	gen, left uint64
}

// open: a copy came under a generation it hasn't left.
func (p presence) open() bool { return p.gen > p.left }

// readPresence is the person's presence in the contact's room at pairing k.
func readPresence(ctx context.Context, q rowQuerier, h hostedRoom) (presence, error) {
	var p presence
	err := q.QueryRowContext(ctx, `SELECT gen, left_gen FROM remote_room_presence WHERE contact = ? AND pairing_epoch = ? AND room = ?`,
		h.contact, h.epoch, h.room).Scan(&p.gen, &p.left)
	if errors.Is(err, sql.ErrNoRows) {
		return presence{}, nil
	}
	return p, err
}

// personCopy is a copy for this side's person: the contact's room it is
// a copy of, the generation it came under, and when.
type personCopy struct {
	hostedRoom
	gen uint64
	at  time.Time
}

// notePersonCopy records the copy, and answers whether the person gets
// it: only above the generation it left.
func notePersonCopy(ctx context.Context, tx *sql.Tx, c personCopy) (bool, error) {
	p, err := readPresence(ctx, tx, c.hostedRoom)
	if err != nil || c.gen <= p.left {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO remote_room_presence (contact, pairing_epoch, room, gen, since, new_gen) VALUES (?1, ?2, ?3, ?4, ?5, ?4)
ON CONFLICT (contact, pairing_epoch, room) DO UPDATE SET
    since = CASE WHEN excluded.gen > remote_room_presence.gen THEN excluded.since ELSE remote_room_presence.since END,
    new_gen = CASE WHEN excluded.gen > remote_room_presence.gen THEN excluded.new_gen ELSE remote_room_presence.new_gen END,
    gen = MAX(remote_room_presence.gen, excluded.gen)`, c.contact, c.epoch, c.room, c.gen, stamp(c.at))
	return true, err
}

// personCopyStale: a copy for this side's person alone, under a
// generation it has left, so nobody here gets it.
func personCopyStale(ctx context.Context, tx *sql.Tx, contact string, m messaging.Message) (bool, error) {
	if len(m.To) > 0 {
		return false, nil
	}
	k, err := currentPairing(ctx, tx, contact)
	if err != nil {
		return false, err
	}
	p, err := readPresence(ctx, tx, hostedRoom{k, m.Room})
	return m.Person.Gen <= p.left, err
}

// personCopyRecipients are who here gets a copy for this side's person:
// its agents, and the operator while the person is in the room.
func personCopyRecipients(ctx context.Context, tx *sql.Tx, k pairingKey, r newRow) ([]string, error) {
	in, err := notePersonCopy(ctx, tx, personCopy{hostedRoom{k, r.m.Room}, r.m.Person.Gen, r.now})
	to := slices.Clone(r.m.To)
	if in {
		to = append(to, protocol.OperatorID)
	}
	return to, err
}

// withoutOperator are the recipients but the operator.
func withoutOperator(recipients []string) []string {
	return slices.DeleteFunc(slices.Clone(recipients), func(r string) bool { return r == protocol.OperatorID })
}

// leavePresence closes the person's presence in the contact's room and
// answers the generation it leaves.
func leavePresence(ctx context.Context, tx *sql.Tx, l presenceLeave) (uint64, error) {
	h, at := l.room, l.at
	p, err := readPresence(ctx, tx, h)
	if err != nil {
		return 0, err
	}
	if !p.leaves(l.gen) {
		return 0, ErrNotInHostedRoom
	}
	_, err = tx.ExecContext(ctx, `UPDATE remote_room_presence SET left_gen = gen, left_at = ? WHERE contact = ? AND pairing_epoch = ? AND room = ?`,
		stamp(at), h.contact, h.epoch, h.room)
	return p.gen, err
}

// presenceLeave is this workspace's person leaving room at at, in the
// membership gen, 0 for the open one (#664).
type presenceLeave struct {
	room hostedRoom
	gen  uint64
	at   time.Time
}

// leaves: the presence is open, in the membership gen names.
func (p presence) leaves(gen uint64) bool {
	if !p.open() {
		return false
	}
	return gen == 0 || gen == p.gen
}

// RoomPost is this workspace's person posting to a room the contact
// hosts (#643).
type RoomPost struct {
	OperationID, Contact, Room, Text string
	// Epoch is the pairing the post was written for: 0 for the current one.
	Epoch int64
	// Gen is the membership the post was written in: 0 for the current
	// one. A post written before a removal never goes into the next
	// membership (#663).
	Gen uint64
	// InReplyTo is a copy from that room that came here, by its ID here;
	// "" for none.
	InReplyTo string
	AuditID   int64
	Now       time.Time
	// Seal is the operator's client's seal of the post (#662), sent as the
	// post's own once Signs finds it signs the post exactly as queued.
	Seal  []byte
	Signs func(messaging.Message) error
}

// sealer is what seals the post: the operator's own seal, once it signs
// exactly m; none without one.
func (p RoomPost) sealer(m messaging.Message) (PeerSealer, error) {
	if len(p.Seal) == 0 {
		return nil, nil
	}
	if p.Signs != nil {
		if err := p.Signs(m); err != nil {
			return nil, err
		}
	}
	seal := p.Seal
	return func(string, messaging.Message) []byte { return seal }, nil
}

// fingerprint is what the post's operation ID stands for.
func (p RoomPost) fingerprint() []byte {
	parts := []string{p.Room, p.Text, p.InReplyTo, strconv.FormatInt(p.Epoch, 10)}
	if p.Gen != 0 { // a post naming no membership keeps the fingerprint it had before (#663)
		parts = append(parts, strconv.FormatUint(p.Gen, 10))
	}
	return operationFingerprint("room post", p.Contact, parts...)
}

// OperatorRoomPost queues the person's post for the room's host, under
// the generation the person is in it at. The same operation ID again
// answers the post it queued.
func (s *Store) OperatorRoomPost(ctx context.Context, p RoomPost) (ContactSent, error) {
	op := operation{p.OperationID, "room_post", p.Contact, p.fingerprint(), p.AuditID, p.Now}
	key := messageKey{p.Contact, messaging.DirOut, p.OperationID}
	var sent ContactSent
	err := s.operationTx(ctx, op, func(tx *sql.Tx, replay bool) error {
		if sent.Replayed = replay; replay {
			return heldSend(ctx, tx, key, &sent)
		}
		m, err := roomPostMessage(ctx, tx, p)
		if err != nil {
			return err
		}
		sealer, err := p.sealer(m)
		if err != nil {
			return err
		}
		sent.Row, err = queueIn(ctx, tx, outgoing{key: key, m: m, now: p.Now, sealer: sealer})
		return err
	})
	return sent, err
}

// sameMembership: the post was written in the membership open now, or
// names none.
func (p RoomPost) sameMembership(in presence) bool { return p.Gen == 0 || p.Gen == in.gen }

// heldSend is a replayed send as it was queued.
func heldSend(ctx context.Context, tx *sql.Tx, key messageKey, sent *ContactSent) error {
	held, _, err := messageRow(ctx, tx, key)
	if err != nil {
		return err
	}
	rows := []messaging.Row{held.Row}
	err = withKept(ctx, tx, rows)
	sent.Row = rows[0]
	return err
}

// postMembership is the pairing and presence a post goes under:
// ErrNotInHostedRoom when it was written for another pairing, or the
// person isn't in the room, or is in it under another membership.
func postMembership(ctx context.Context, tx *sql.Tx, p RoomPost) (pairingKey, presence, error) {
	k, err := currentPairing(ctx, tx, p.Contact)
	if err != nil {
		return k, presence{}, err
	}
	if p.Epoch != 0 && p.Epoch != k.epoch {
		return k, presence{}, ErrNotInHostedRoom
	}
	in, err := readPresence(ctx, tx, hostedRoom{k, p.Room})
	if err == nil && !p.takenBy(in) {
		err = ErrNotInHostedRoom
	}
	return k, in, err
}

// takenBy: the presence is open, in the membership the post names.
func (p RoomPost) takenBy(in presence) bool { return in.open() && p.sameMembership(in) }

// roomPostMessage is the post as it travels: the person's own, under its
// open generation, answering the host's message its parent is a copy of.
func roomPostMessage(ctx context.Context, tx *sql.Tx, p RoomPost) (messaging.Message, error) {
	k, in, err := postMembership(ctx, tx, p)
	if err != nil {
		return messaging.Message{}, err
	}
	reply, err := roomCopyParent(ctx, tx, k, p)
	m := messaging.Message{ID: p.OperationID, Text: p.Text, Room: p.Room, ReplyTo: reply,
		Person: &messaging.RoomPerson{Post: true, Gen: in.gen}}
	if err == nil && !validOutgoing(m) {
		err = messaging.ErrInvalid
	}
	return m, err
}

// roomCopyParent is the host's message the post answers: a copy of that
// room's that came here, by the host's ID; none without a parent.
func roomCopyParent(ctx context.Context, tx *sql.Tx, k pairingKey, p RoomPost) (messaging.ReplyRef, error) {
	if p.InReplyTo == "" {
		return messaging.ReplyRef{}, nil
	}
	var remoteID string
	err := tx.QueryRowContext(ctx, `SELECT ri.remote_id FROM remote_imports ri
JOIN peer_message_rooms pr ON pr.contact = ri.contact AND pr.pairing_epoch = ri.pairing_epoch AND pr.direction = 'in' AND pr.message_id = ri.remote_id
WHERE ri.contact = ? AND ri.pairing_epoch = ? AND ri.local_id = ? AND ri.state = 'imported' AND pr.room = ?`,
		k.contact, k.epoch, p.InReplyTo, p.Room).Scan(&remoteID)
	if errors.Is(err, sql.ErrNoRows) {
		return messaging.ReplyRef{}, ErrNotFromRoom
	}
	return messaging.ReplyRef{ID: remoteID, Author: messaging.ReplyByReceiver}, err
}

// peopleInfo lists the room's current people, sorted by contact, at most
// protocol.ListedRoomMembers, with their total.
func (s *Store) peopleInfo(ctx context.Context, room *protocol.RoomInfo) error {
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM room_remote_members r `+currentMemberJoin+`
WHERE r.room_id = ? AND r.agent_id = ''`, room.ID).Scan(&room.PeopleTotal)
	if err != nil {
		return err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT r.contact, COALESCE(NULLIF(c.local_name, ''), c.name), r.joined_at FROM room_remote_members r `+currentMemberJoin+`
WHERE r.room_id = ? AND r.agent_id = '' ORDER BY r.contact LIMIT ?`, room.ID, protocol.ListedRoomMembers)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p protocol.RoomPerson
		if err := rows.Scan(&p.Contact, &p.Workspace, &p.Since); err != nil {
			return err
		}
		room.People = append(room.People, p)
	}
	room.PeopleTruncated = room.PeopleTotal > len(room.People)
	return rows.Err()
}
