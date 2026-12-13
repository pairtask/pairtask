package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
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
    assigned       TEXT NOT NULL DEFAULT '',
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
	_, err := tx.ExecContext(ctx, `INSERT INTO peer_message_rooms (contact, pairing_epoch, direction, message_id, room, author_contact, author_label, author_agent, assigned)
VALUES (?1, `+currentEpochOf1+`, ?2, ?3, ?4, ?5, ?6, ?7, ?8)`, key.contact, key.direction, key.id, m.Room, a.Contact, a.Label, a.Agent, strings.Join(m.Assigned, "\n"))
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
		var room, assigned string
		var a messaging.RoomAuthor
		err := q.QueryRowContext(ctx, `SELECT room, author_contact, author_label, author_agent, assigned FROM peer_message_rooms
WHERE contact = ? AND pairing_epoch = ? AND direction = ? AND message_id = ?`,
			r.Contact, epochOf(r.PairingEpoch), r.Direction, r.ID).Scan(&room, &a.Contact, &a.Label, &a.Agent, &assigned)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		r.Room = room
		if assigned != "" {
			r.Assigned = strings.Split(assigned, "\n")
		}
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
	if !sameRoomFields(rows[0].Message, m) {
		return fmt.Errorf("%w: the same message with another room", messaging.ErrConflict)
	}
	return nil
}

// sameRoomFields: both name the same room, author and assignees.
func sameRoomFields(a, b messaging.Message) bool {
	return a.Room == b.Room && authorOf(a) == authorOf(b) && slices.Equal(a.Assigned, b.Assigned)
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

// roomPostAudience is who a guest's post to room gets here (#622): the
// room's local members and the operator, as a "*" to that room does.
func roomPostAudience(ctx context.Context, tx *sql.Tx, room string) ([]string, error) {
	members, err := queryStrings(ctx, tx, `SELECT agent_id FROM room_members WHERE room_id = ? ORDER BY agent_id`, room)
	if err != nil {
		return nil, err
	}
	return append(members, protocol.OperatorID), nil
}

// roomPostRefuses refuses a room post (a room, no recipients) whose
// sender isn't a current member of that room here.
func roomPostRefuses(ctx context.Context, tx *sql.Tx, contact string, m messaging.Message) (bool, error) {
	if m.Room == "" || len(m.To) > 0 {
		return false, nil
	}
	if m.From == "" {
		return true, nil
	}
	var n int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM room_remote_members r `+currentMemberJoin+`
WHERE r.room_id = ? AND r.contact = ? AND r.agent_id = ?`, m.Room, contact, m.From).Scan(&n)
	return n == 0, err
}

// importedRoom is an import's room, as its sender stated it: the room,
// the author of a relayed post, the recipients it assigns, and whether it
// is a guest's post to a room here (no recipients on the wire) rather
// than a copy of a room there sent to agents here.
type importedRoom struct {
	room     string
	author   messaging.RoomAuthor
	assigned []string
	post     bool
}

// assigns: a copy of a room there that assigns recipients here.
func (r importedRoom) assigns() bool { return !r.post && len(r.assigned) > 0 }

// postBy: a guest's post, by an agent there.
func (r importedRoom) postBy(sender string) bool { return r.post && sender != "" }

// importRoom is an import's room; the zero value for one without.
func importRoom(ctx context.Context, tx *sql.Tx, imp RemoteImport) (importedRoom, error) {
	var r importedRoom
	var to sql.NullString
	var assigned string
	err := tx.QueryRowContext(ctx, `SELECT r.room, r.author_contact, r.author_label, r.author_agent, r.assigned, m.to_agents FROM peer_message_rooms r
JOIN peer_messages m ON m.contact = r.contact AND COALESCE(NULLIF(m.pairing_epoch, 0), 1) = r.pairing_epoch AND m.direction = r.direction AND m.message_id = r.message_id
WHERE r.contact = ? AND r.pairing_epoch = ? AND r.direction = 'in' AND r.message_id = ?`, imp.Contact, imp.source().epoch, imp.RemoteID).
		Scan(&r.room, &r.author.Contact, &r.author.Label, &r.author.Agent, &assigned, &to)
	if errors.Is(err, sql.ErrNoRows) {
		return importedRoom{}, nil
	}
	if assigned != "" {
		r.assigned = strings.Split(assigned, "\n")
	}
	r.post = !to.Valid || to.String == "" || to.String == "null"
	return r, err
}

// importShared: a guest's room post needs only its membership, checked as
// it arrived and again here; anything else needs its recipients shared.
func importShared(ctx context.Context, tx *sql.Tx, imp RemoteImport) (bool, error) {
	r, err := importRoom(ctx, tx, imp)
	if err != nil {
		return false, err
	}
	if r.post {
		refused, err := roomPostRefuses(ctx, tx, imp.Contact, messaging.Message{Room: r.room, From: imp.Sender})
		return !refused, err
	}
	return allGranted(ctx, tx, imp.Contact, imp.Recipients)
}

// placeInRoom puts a guest's room post into its room here, as a "*" to it;
// a copy of a room there names that room and its author, shown only.
func placeInRoom(ctx context.Context, tx *sql.Tx, imp RemoteImport, msg *protocol.Message) error {
	r, err := importRoom(ctx, tx, imp)
	if err != nil || r.room == "" {
		return err
	}
	if r.post {
		msg.To, msg.Room, msg.Group = protocol.Broadcast, r.room, nil
		return nil
	}
	msg.Remote.Room = r.room
	if r.author.Agent != "" {
		msg.Remote.Author = r.author.Agent + "@" + r.author.Label
	}
	return nil
}

// importAssignments assigns a room copy's reply to the recipients here
// its sender's operator tagged (#622), with the message, and names them.
func importAssignments(ctx context.Context, tx *sql.Tx, imp RemoteImport, msg protocol.Message) ([]string, error) {
	r, err := importRoom(ctx, tx, imp)
	if err != nil || !r.assigns() {
		return nil, err
	}
	var assigned []string
	for _, agent := range r.assigned {
		if slices.Contains(imp.Recipients, agent) {
			assigned = append(assigned, agent)
		}
	}
	return assigned, insertAssignments(ctx, tx, OperatorMessage{Msg: msg, Assignees: assigned})
}

// importSession is the session an import reaches agent under: the
// operator's inbox for the operator, else the session staged for it.
func importSession(imp RemoteImport, agent string) string {
	if agent == protocol.OperatorID {
		return OperatorInboxSession
	}
	return imp.Sessions[agent]
}

// RoomCopy is one room post as the room owner sends it to a paired
// workspace's members of that room (#622).
type RoomCopy struct {
	Contact string
	To      []string // the workspace's members of the room, the author excluded
	Msg     protocol.Message
	Text    string
	// Author is the guest who wrote a post relayed on; nil for this side's
	// own post, sent as from its sender.
	Author *messaging.RoomAuthor
	// Assigned are the members there the post assigns its reply to.
	Assigned []string
	Now      time.Time
	Sealer   PeerSealer
}

// QueueRoomCopy queues a room post's copy for one workspace. This side's
// own post goes as from its sender, who must be shared there like any
// sender; a relayed guest post goes from this side's operator, naming its
// author. Its local message is kept already: this queues only the copy.
func (s *Store) QueueRoomCopy(ctx context.Context, c RoomCopy) error {
	to := slices.Clone(c.To)
	slices.Sort(to)
	m := messaging.Message{ID: c.Msg.MessageID, Text: c.Text, To: to, Room: c.Msg.Room, Author: c.Author, Assigned: c.Assigned}
	if c.Author == nil && c.Msg.From != protocol.OperatorID {
		m.From = c.Msg.From
	}
	if !validOutgoing(m) {
		return fmt.Errorf("%w: room copy", messaging.ErrInvalid)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	o := outgoing{key: messageKey{c.Contact, messaging.DirOut, m.ID}, m: m, now: c.Now, localID: m.ID, sealer: c.Sealer, waits: true}
	if _, err := queueIn(ctx, tx, o); err != nil {
		return err
	}
	return tx.Commit()
}

// ContactLabel is the name a contact gave itself, "" when unknown.
func (s *Store) ContactLabel(ctx context.Context, contact string) (string, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	return contactLabel(ctx, tx, contact)
}

// roomParent is the room post a guest's reply answers (#622): a copy this
// side sent the guest's workspace in the same pairing, in the room the
// reply posts to, to the guest. "" when the reply is no such answer.
func roomParent(ctx context.Context, tx *sql.Tx, imp RemoteImport) (string, error) {
	r, err := importRoom(ctx, tx, imp)
	if err != nil || !r.postBy(imp.Sender) {
		return "", err
	}
	var localID string
	var to sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT pm.local_id, pm.to_agents FROM peer_messages pm
JOIN peer_message_rooms pr ON pr.contact = pm.contact AND pr.pairing_epoch = COALESCE(NULLIF(pm.pairing_epoch, 0), 1)
    AND pr.direction = pm.direction AND pr.message_id = pm.message_id
WHERE pm.contact = ? AND pm.pairing_epoch = ? AND pm.direction = 'out' AND pm.message_id = ? AND pr.room = ?
    AND pm.local_id IS NOT NULL`, imp.Contact, imp.source().epoch, imp.ReplyTo.ID, r.room).Scan(&localID, &to)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	addressed, err := groupList(to)
	if err != nil || !slices.Contains(addressed, imp.Sender) {
		return "", err
	}
	return localID, nil
}

// keepBeside stores what a new message carries beside its row: its seal,
// its file references and its room.
func keepBeside(ctx context.Context, tx *sql.Tx, key messageKey, m messaging.Message) error {
	if err := keepSeal(ctx, tx, key, m.Seal); err != nil {
		return err
	}
	if err := keepFiles(ctx, tx, key, m.Files); err != nil {
		return err
	}
	return keepRoom(ctx, tx, key, m)
}

// forAgents: a message for agents, not a human: one naming its recipients,
// or a guest's room post (#622), whose recipients are the room's.
func forAgents(m messaging.Message) bool { return len(m.To) > 0 || m.Room != "" }
