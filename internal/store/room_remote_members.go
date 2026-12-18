package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Remote room members (#622): an agent of a paired workspace the operator
// added to a local room. It is its own record, the contact's key and the
// agent ID as given, so no spelling ever reaches a local agent with the same
// name. It holds only at the contact's current pairing epoch: a new pairing,
// unpairing or blocking ends it.
const roomRemoteMembersSchema = `
CREATE TABLE IF NOT EXISTS room_remote_members (
    room_id       TEXT NOT NULL,
    contact       TEXT NOT NULL,
    agent_id      TEXT NOT NULL,
    pairing_epoch INTEGER NOT NULL,
    joined_at     TEXT NOT NULL,
    PRIMARY KEY (room_id, contact, agent_id)
);
CREATE INDEX IF NOT EXISTS room_remote_members_by_contact ON room_remote_members(contact, room_id);
`

// currentEpochOf2 is the current pairing epoch of the contact in ?2.
const currentEpochOf2 = `COALESCE((SELECT ce.pairing_epoch FROM peer_contacts ce WHERE ce.identity_key = ?2), 1)`

// dropRemoteMemberships ends a contact's room memberships, in the
// transaction that ends or replaces its pairing.
func dropRemoteMemberships(ctx context.Context, tx execer, contact string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM room_remote_members WHERE contact = ?`, contact); err != nil {
		return err
	}
	return dropRoomPeople(ctx, tx, contact)
}

// RemoteRoomMember is one paired workspace's agent in one local room.
type RemoteRoomMember struct {
	Room, Contact, Agent string
}

// ErrNotSharedHere: the paired workspace doesn't share that agent with this
// one, so it can't join a room here.
var ErrNotSharedHere = errors.New("that workspace doesn't share this agent with you")

// JoinRemoteRoom adds a paired workspace's agent to a room, creating the
// room if needed, at the contact's current pairing. The agent must be in the
// directory the contact sent for that pairing; the contact must be paired
// and confirmed.
func (s *Store) JoinRemoteRoom(ctx context.Context, m RemoteRoomMember) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := joinRemoteRoom(ctx, tx, m); err != nil {
		return err
	}
	return tx.Commit()
}

// joinRemoteRoom is JoinRemoteRoom inside the caller's transaction.
func joinRemoteRoom(ctx context.Context, tx *sql.Tx, m RemoteRoomMember) error {
	if err := requireActive(ctx, tx, m.Contact); err != nil {
		return err
	}
	shared, err := sharedHere(ctx, tx, m.Contact, m.Agent)
	if err != nil {
		return err
	}
	if !shared {
		return ErrNotSharedHere
	}
	if err := requireRoomPeer(ctx, tx, m.Contact); err != nil {
		return err
	}
	now := stamp(time.Now())
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO rooms (id, created_at) VALUES (?, ?)`, m.Room, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO room_remote_members (room_id, contact, agent_id, pairing_epoch, joined_at)
VALUES (?1, ?2, ?3, `+currentEpochOf2+`, ?4)
ON CONFLICT (room_id, contact, agent_id) DO UPDATE SET pairing_epoch = excluded.pairing_epoch,
    joined_at = CASE WHEN room_remote_members.pairing_epoch = excluded.pairing_epoch THEN room_remote_members.joined_at ELSE excluded.joined_at END`,
		m.Room, m.Contact, m.Agent, now); err != nil {
		return err
	}
	return nil
}

// roomPeerVersion is the first peer messaging version that carries rooms
// (messaging.RoomVersion).
const roomPeerVersion = 15

// ErrRoomPeerTooOld: the paired workspace runs a version that carries no
// rooms; it must upgrade first.
var ErrRoomPeerTooOld = errors.New("that workspace runs an older Pairtask without rooms; it needs to upgrade first")

// requireRoomPeer refuses a contact whose last session spoke a version
// below roomPeerVersion; one never seen yet is allowed, and gets no room
// copies until it speaks one.
func requireRoomPeer(ctx context.Context, tx rowQuerier, contact string) error {
	var v sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT peer_version FROM peer_contacts WHERE identity_key = ?`, contact).Scan(&v); err != nil {
		return err
	}
	if v.Valid && v.Int64 < roomPeerVersion {
		return ErrRoomPeerTooOld
	}
	return nil
}

// sharedHere: the contact's current directory lists agent.
func sharedHere(ctx context.Context, q rowsQuerier, contact, agent string) (bool, error) {
	agents, err := storedDirectory(ctx, q, contact)
	if err != nil {
		return false, err
	}
	for _, a := range agents {
		if a == agent {
			return true, nil
		}
	}
	return false, nil
}

// LeaveRemoteRoom removes a remote membership; copies already queued stay.
func (s *Store) LeaveRemoteRoom(ctx context.Context, m RemoteRoomMember) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM room_remote_members WHERE room_id = ? AND contact = ? AND agent_id = ?`, m.Room, m.Contact, m.Agent)
	return err
}

// currentMemberJoin keeps the members whose contact is still at the
// pairing they joined under, unpaired by neither side.
const currentMemberJoin = `JOIN peer_contacts c ON c.identity_key = r.contact AND c.pairing_epoch = r.pairing_epoch AND c.unpaired_at = '' AND c.peer_state != 'unpaired'`

// RemoteRoomMembers are the room's current remote members, sorted.
func (s *Store) RemoteRoomMembers(ctx context.Context, room string) ([]RemoteRoomMember, error) {
	listed, err := s.currentRemoteMembers(ctx, room, -1)
	out := make([]RemoteRoomMember, 0, len(listed))
	for _, m := range listed {
		out = append(out, RemoteRoomMember{Room: room, Contact: m.Contact, Agent: m.Agent})
	}
	return out, err
}

// IsRemoteRoomMember: (contact, agent) is a current member of room.
func (s *Store) IsRemoteRoomMember(ctx context.Context, m RemoteRoomMember) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM room_remote_members r `+currentMemberJoin+`
WHERE r.room_id = ? AND r.contact = ? AND r.agent_id = ?`, m.Room, m.Contact, m.Agent).Scan(&n)
	return n != 0, err
}

// remoteMemberInfo fills the room's current remote members as RoomInfo
// lists them, at most protocol.ListedRoomMembers, with their total (#659).
func (s *Store) remoteMemberInfo(ctx context.Context, room *protocol.RoomInfo) error {
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM room_remote_members r `+currentMemberJoin+`
WHERE r.room_id = ? AND r.agent_id != ''`, room.ID).Scan(&room.RemoteMembersTotal)
	if err != nil {
		return err
	}
	if room.RemoteMembers, err = s.currentRemoteMembers(ctx, room.ID, protocol.ListedRoomMembers); err != nil {
		return err
	}
	room.RemoteMembersTruncated = room.RemoteMembersTotal > len(room.RemoteMembers)
	return nil
}

// currentRemoteMembers are the room's current remote members, with what
// this side calls each workspace, sorted; at most limit, -1 for all.
func (s *Store) currentRemoteMembers(ctx context.Context, room string, limit int) ([]protocol.RoomRemoteMember, error) {
	return currentRemoteMembersIn(ctx, s.db, room, limit)
}

// currentRemoteMembersIn is currentRemoteMembers inside q.
func currentRemoteMembersIn(ctx context.Context, q rowsQuerier, room string, limit int) ([]protocol.RoomRemoteMember, error) {
	rows, err := q.QueryContext(ctx, `SELECT r.agent_id, r.contact, COALESCE(NULLIF(c.local_name, ''), c.name) FROM room_remote_members r `+currentMemberJoin+`
WHERE r.room_id = ? AND r.agent_id != '' ORDER BY r.contact, r.agent_id LIMIT ?`, room, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []protocol.RoomRemoteMember
	for rows.Next() {
		var m protocol.RoomRemoteMember
		if err := rows.Scan(&m.Agent, &m.Contact, &m.Workspace); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
