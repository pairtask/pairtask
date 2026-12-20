package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// HostedRooms reads the pairing and its open memberships in a single
// snapshot. A paused pairing remains visible. The outer join distinguishes
// a paired host with no rooms from one that is no longer paired.
func (s *Store) HostedRooms(ctx context.Context, contact string) (protocol.HostedRoomList, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return protocol.HostedRoomList{}, err
	}
	defer tx.Rollback()
	list, err := personRooms(ctx, tx, contact)
	if err != nil {
		return protocol.HostedRoomList{}, err
	}
	if err := addAgentRooms(ctx, tx, &list); err != nil {
		return protocol.HostedRoomList{}, err
	}
	return list, nil
}

// The person's open generations also cover hosts predating membership
// updates. A personal leave closes a generation before the host replies.
func personRooms(ctx context.Context, tx *sql.Tx, contact string) (protocol.HostedRoomList, error) {
	list := protocol.HostedRoomList{Contact: contact, Rooms: []protocol.HostedRoom{}}
	rows, err := tx.QueryContext(ctx, `SELECT c.pairing_epoch, COUNT(p.room) OVER (),
 COALESCE(p.room,''),COALESCE(p.gen,0),COALESCE(p.since,'')
 FROM peer_contacts c LEFT JOIN remote_room_presence p
 ON p.contact=c.identity_key AND p.pairing_epoch=c.pairing_epoch AND p.gen>p.left_gen
 WHERE c.identity_key=? AND c.unpaired_at='' AND c.peer_state!='unpaired'
 ORDER BY p.room LIMIT ?`, contact, protocol.ListedRooms)
	if err != nil {
		return protocol.HostedRoomList{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var r protocol.HostedRoom
		if err := rows.Scan(&list.Pairing, &list.Total, &r.Room, &r.Gen, &r.Since); err != nil {
			return protocol.HostedRoomList{}, err
		}
		if r.Room != "" {
			list.Rooms = append(list.Rooms, r)
		}
	}
	if err := rows.Err(); err != nil {
		return protocol.HostedRoomList{}, err
	}
	if list.Pairing == 0 {
		return protocol.HostedRoomList{}, messaging.ErrUnknownContact
	}
	list.Truncated = list.Total > len(list.Rooms)
	return list, nil
}

// Read the host's current agent memberships for that same pairing, even
// for offline agents and rooms in which nobody has posted. Each state
// already bounds and sorts the agent IDs.
func addAgentRooms(ctx context.Context, tx *sql.Tx, list *protocol.HostedRoomList) error {
	rows, err := tx.QueryContext(ctx, `SELECT room, agents, COUNT(*) OVER ()
 FROM hosted_room_members WHERE contact=? AND pairing_epoch=? AND agents!=''
 ORDER BY room LIMIT ?`, list.Contact, list.Pairing, protocol.ListedRooms)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var room, agents string
		if err := rows.Scan(&room, &agents, &list.AgentRoomsTotal); err != nil {
			return err
		}
		list.AgentRooms = append(list.AgentRooms, protocol.HostedRoomAgents{Room: room, Agents: splitAgents(agents)})
	}
	list.AgentRoomsTruncated = list.AgentRoomsTotal > len(list.AgentRooms)
	return rows.Err()
}

// MemberRooms are HostedRooms for every confirmed paired workspace, in key
// order (#663).
func (s *Store) MemberRooms(ctx context.Context) ([]protocol.HostedRoomList, error) {
	contacts, err := s.confirmedContacts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.HostedRoomList, 0, len(contacts))
	for _, c := range contacts {
		list, err := s.HostedRooms(ctx, c.IdentityKey)
		if errors.Is(err, messaging.ErrUnknownContact) {
			continue // unpaired since it was listed
		}
		if err != nil {
			return nil, err
		}
		out = append(out, list)
	}
	return out, nil
}
