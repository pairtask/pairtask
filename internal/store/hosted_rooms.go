package store

import (
	"context"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// HostedRooms reads the pairing and its open memberships in a single
// snapshot. A paused pairing remains visible. The outer join distinguishes
// a paired host with no rooms from one that is no longer paired.
func (s *Store) HostedRooms(ctx context.Context, contact string) (protocol.HostedRoomList, error) {
	list := protocol.HostedRoomList{Contact: contact, Rooms: []protocol.HostedRoom{}}
	rows, err := s.db.QueryContext(ctx, `SELECT c.pairing_epoch, COUNT(p.room) OVER (),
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
