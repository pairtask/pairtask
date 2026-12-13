package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
)

// A message's room with a contact (#622): the local room a relayed room
// post belongs to, and, for a guest's post the room owner relays on, its
// author. Kept beside the message like its file references, per pairing,
// so released rows keep their shape.

const peerRoomsSchema = `
CREATE TABLE IF NOT EXISTS peer_message_rooms (
    contact        TEXT NOT NULL,
    pairing_epoch  INTEGER NOT NULL,
    direction      TEXT NOT NULL,
    message_id     TEXT NOT NULL,
    room           TEXT NOT NULL,
    author_contact TEXT NOT NULL DEFAULT '',
    author_label   TEXT NOT NULL DEFAULT '',
    author_agent   TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (contact, pairing_epoch, direction, message_id)
);
`

// ErrRoomsUnsupported refuses a room message for a contact whose last
// session agreed a version that carries no rooms.
var ErrRoomsUnsupported = errors.New("that workspace's pairtask predates rooms; it needs to upgrade first")

// KeepsRooms: this store keeps rooms, so its sessions speak
// messaging.RoomVersion.
func (p *PeerMessages) KeepsRooms() bool { return true }

// keepRoom stores a new message's room and author beside it, in the
// contact's current pairing.
func keepRoom(ctx context.Context, tx *sql.Tx, key messageKey, m messaging.Message) error {
	if m.Room == "" {
		return nil
	}
	a := authorOf(m)
	_, err := tx.ExecContext(ctx, `INSERT INTO peer_message_rooms (contact, pairing_epoch, direction, message_id, room, author_contact, author_label, author_agent)
VALUES (?1, `+currentEpochOf1+`, ?2, ?3, ?4, ?5, ?6, ?7)`, key.contact, key.direction, key.id, m.Room, a.Contact, a.Label, a.Agent)
	return err
}

// authorOf is m's relayed author, empty for its sender's own post.
func authorOf(m messaging.Message) messaging.RoomAuthor {
	if m.Author == nil {
		return messaging.RoomAuthor{}
	}
	return *m.Author
}

// withRooms gives rows their room and author, each from its own pairing.
func withRooms(ctx context.Context, q rowQuerier, rows []messaging.Row) error {
	for i := range rows {
		r := &rows[i]
		var room string
		var a messaging.RoomAuthor
		err := q.QueryRowContext(ctx, `SELECT room, author_contact, author_label, author_agent FROM peer_message_rooms
WHERE contact = ? AND pairing_epoch = ? AND direction = ? AND message_id = ?`,
			r.Contact, epochOf(r.PairingEpoch), r.Direction, r.ID).Scan(&room, &a.Contact, &a.Label, &a.Agent)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		r.Room = room
		if a.Agent != "" {
			r.Author = &a
		}
	}
	return nil
}

// roomsCarried refuses a new room message for a contact whose last
// session, in its current pairing, agreed a version that carries no rooms.
// One whose version isn't known yet is let through.
func roomsCarried(ctx context.Context, tx *sql.Tx, o outgoing) error {
	if o.m.Room == "" {
		return nil
	}
	var version int
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(peer_version, 0) FROM peer_contacts WHERE identity_key = ?`, o.key.contact).Scan(&version)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if version > 0 && version < int(messaging.RoomVersion) {
		return ErrRoomsUnsupported
	}
	return nil
}

// sameRoom: the message kept under key has exactly this room and author;
// anything else is the same ID with other content.
func sameRoom(ctx context.Context, tx *sql.Tx, key messageKey, m messaging.Message) error {
	rows := []messaging.Row{{Contact: key.contact, Direction: key.direction, Message: messaging.Message{ID: key.id}}}
	if err := withRooms(ctx, tx, rows); err != nil {
		return err
	}
	held := rows[0].Message
	if held.Room != m.Room || authorOf(held) != authorOf(m) {
		return fmt.Errorf("%w: the same message with another room", messaging.ErrConflict)
	}
	return nil
}

// pruneRooms drops the rooms of messages no longer kept.
func pruneRooms(ctx context.Context, tx *sql.Tx, contact string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM peer_message_rooms WHERE contact = ?1 AND NOT EXISTS (SELECT 1 FROM peer_messages m
    WHERE m.contact = peer_message_rooms.contact AND COALESCE(NULLIF(m.pairing_epoch, 0), 1) = peer_message_rooms.pairing_epoch
        AND m.direction = peer_message_rooms.direction AND m.message_id = peer_message_rooms.message_id)`, contact)
	return err
}

// pruneRoomsStep is pruneRooms as a collection step.
func pruneRoomsStep(ctx context.Context, tx *sql.Tx, contact string, _ time.Time) error {
	return pruneRooms(ctx, tx, contact)
}
