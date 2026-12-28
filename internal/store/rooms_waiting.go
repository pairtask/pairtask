package store

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// roomsSeenSchema keeps how far the person has seen each room's tags, by
// the message sequence here; contact is the room's host, ” for a room
// here.
const roomsSeenSchema = `
CREATE TABLE IF NOT EXISTS rooms_seen (
    contact TEXT NOT NULL,
    room    TEXT NOT NULL,
    seq     INTEGER NOT NULL,
    PRIMARY KEY (contact, room)
);
`

// waitingTags are the posts that tag the operator and wait, newest first:
// in a room here, or as a copy from a room a paired workspace hosts, until
// acknowledged or seen. A copy waits only in the membership it came under:
// one the person left, or was added to again since, leaves it in history.
// A message's mentions name the operator only for a
// tag that was signed (importedRoom.mentions).
const waitingTags = `WITH tags AS (
    SELECT m.seq AS seq, m.ts AS at, CASE WHEN COALESCE(mm.room, '') != '' THEN '' ELSE COALESCE(ri.contact, '') END AS contact,
        COALESCE(NULLIF(mm.room, ''), pr.room, '') AS room, CASE WHEN COALESCE(mm.room, '') != '' THEN mm.message_id ELSE COALESCE(ri.remote_id, '') END AS id,
        COALESCE(mm.remote_contact, '') AS by_contact,
        CASE WHEN mm.origin = 'remote' THEN COALESCE(mm.remote_sender, '') WHEN m.sender = 'operator' THEN '' ELSE m.sender END AS by_agent
    FROM durable_inbox i JOIN message_metadata mm USING (message_id) JOIN messages m USING (seq)
        LEFT JOIN remote_imports ri ON ri.local_id = mm.message_id
        LEFT JOIN peer_message_rooms pr ON pr.contact = ri.contact AND pr.pairing_epoch = ri.pairing_epoch AND pr.direction = 'in' AND pr.message_id = ri.remote_id
    WHERE i.agent_id = 'operator' AND i.acknowledged_at IS NULL AND mm.mentions IS NOT NULL
        AND EXISTS (SELECT 1 FROM json_each(mm.mentions) t WHERE t.value = 'operator')
        AND (COALESCE(mm.room, '') != '' OR EXISTS (SELECT 1 FROM remote_room_presence p JOIN peer_contacts c ON c.identity_key = p.contact AND c.pairing_epoch = p.pairing_epoch
            WHERE p.contact = pr.contact AND p.pairing_epoch = pr.pairing_epoch AND p.room = pr.room AND p.gen > p.left_gen AND p.gen = pr.person_to)))
SELECT contact, room, at, seq, id, by_contact, by_agent FROM tags
WHERE room != '' AND seq > COALESCE((SELECT s.seq FROM rooms_seen s WHERE s.contact = tags.contact AND s.room = tags.room), 0)
ORDER BY seq DESC`

// addedRooms are the rooms of paired workspaces the person was added to
// and hasn't seen, newest first.
const addedRooms = `SELECT p.contact, p.room, p.since, p.gen, p.pairing_epoch FROM remote_room_presence p
JOIN peer_contacts c ON c.identity_key = p.contact AND c.pairing_epoch = p.pairing_epoch AND c.unpaired_at = '' AND c.peer_state != 'unpaired'
WHERE p.gen > p.left_gen AND p.new_gen = p.gen ORDER BY p.since DESC, p.room`

// RoomsWaiting are the rooms that wait for this workspace's person.
func (s *Store) RoomsWaiting(ctx context.Context) (protocol.RoomsWaiting, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return protocol.RoomsWaiting{}, err
	}
	defer tx.Rollback()
	w := roomsWaiting{at: map[roomHere]int{}}
	if err := w.readTags(ctx, tx); err != nil {
		return protocol.RoomsWaiting{}, err
	}
	if err := w.readAdded(ctx, tx); err != nil {
		return protocol.RoomsWaiting{}, err
	}
	return w.list(), nil
}

// roomHere names a room as seen from here: its host's key, "" for a room
// of this workspace, and its name.
type roomHere struct{ contact, room string }

// roomsWaiting gathers the rooms, one each.
type roomsWaiting struct {
	rooms []protocol.RoomWaiting
	at    map[roomHere]int
}

// of is the room k's entry.
func (w *roomsWaiting) of(k roomHere) *protocol.RoomWaiting {
	i, ok := w.at[k]
	if !ok {
		i = len(w.rooms)
		w.at[k] = i
		w.rooms = append(w.rooms, protocol.RoomWaiting{Contact: k.contact, Room: k.room})
	}
	return &w.rooms[i]
}

func (w *roomsWaiting) readTags(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, waitingTags)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k roomHere
		var t waitingTag
		var stamped string
		if err := rows.Scan(&k.contact, &k.room, &stamped, &t.seq, &t.id, &t.by.Contact, &t.by.Agent); err != nil {
			return err
		}
		if t.at, err = time.Parse(time.RFC3339Nano, stamped); err != nil {
			return err
		}
		t.addTo(w.of(k))
	}
	return rows.Err()
}

// waitingTag is one post that tags the person.
type waitingTag struct {
	seq uint64
	id  string
	at  time.Time
	by  protocol.RoomTagger
}

// addTo counts the tag in its room; tags come newest first.
func (t waitingTag) addTo(r *protocol.RoomWaiting) {
	r.Tags++
	if t.seq > r.Through {
		r.Through, r.ThroughID = t.seq, t.id
	}
	if r.Since == nil || t.at.Before(*r.Since) {
		r.Since = &t.at
	}
	if len(r.By) < protocol.WaitingTaggers && !slices.Contains(r.By, t.by) {
		r.By = append(r.By, t.by)
	}
}

func (w *roomsWaiting) readAdded(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, addedRooms)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k roomHere
		var stamped string
		var gen uint64
		var pairing int64
		if err := rows.Scan(&k.contact, &k.room, &stamped, &gen, &pairing); err != nil {
			return err
		}
		at, err := time.Parse(time.RFC3339Nano, stamped)
		if err != nil {
			return err
		}
		r := w.of(k)
		r.AddedAt, r.Gen, r.Pairing = &at, gen, pairing
	}
	return rows.Err()
}

// list is what waits in order: tagged rooms by their oldest tag, then the
// others as read, the newest addition first.
func (w *roomsWaiting) list() protocol.RoomsWaiting {
	slices.SortStableFunc(w.rooms, func(a, b protocol.RoomWaiting) int {
		switch {
		case a.Since == nil && b.Since == nil:
			return 0
		case a.Since == nil:
			return 1
		case b.Since == nil:
			return -1
		}
		return a.Since.Compare(*b.Since)
	})
	out := protocol.RoomsWaiting{Rooms: w.rooms[:min(len(w.rooms), protocol.ListedRooms)], Total: len(w.rooms)}
	if out.Rooms == nil {
		out.Rooms = []protocol.RoomWaiting{}
	}
	out.Truncated = out.Total > len(out.Rooms)
	return out
}

// RoomSeen is what the person saw of one room: its tags up to the message
// sequence Through, and that they were added to it in membership Gen of
// pairing Pairing, 0 for no addition: each pairing numbers its memberships
// from 1. Contact is its host, "" for a room here.
type RoomSeen struct {
	Contact, Room string
	Through, Gen  uint64
	Pairing       int64
}

// SeeRoom notes what the person saw. A tag or an addition that came later
// goes on waiting: Through counts only up to the newest message now.
func (s *Store) SeeRoom(ctx context.Context, seen RoomSeen) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := seeTags(ctx, tx, seen); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE remote_room_presence SET new_gen = 0
WHERE contact = ?1 AND room = ?2 AND new_gen = ?3 AND pairing_epoch = ?4`, seen.Contact, seen.Room, int64(seen.Gen), seen.Pairing); err != nil {
		return err
	}
	return tx.Commit()
}

// seeTags notes a room's tags as seen, up to Through or the newest message
// now, whichever is older.
func seeTags(ctx context.Context, tx *sql.Tx, seen RoomSeen) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO rooms_seen (contact, room, seq) VALUES (?1, ?2, MIN(?3, (SELECT COALESCE(MAX(seq), 0) FROM messages)))
ON CONFLICT (contact, room) DO UPDATE SET seq = MAX(rooms_seen.seq, excluded.seq)`, seen.Contact, seen.Room, int64(seen.Through))
	return err
}
