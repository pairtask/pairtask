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
    person_to      INTEGER NOT NULL DEFAULT 0,
    person_post    INTEGER NOT NULL DEFAULT 0,
    author_person  INTEGER NOT NULL DEFAULT 0,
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
	a, p := authorOf(m), personOf(m)
	_, err := tx.ExecContext(ctx, `INSERT INTO peer_message_rooms (contact, pairing_epoch, direction, message_id, room, author_contact, author_label, author_agent, assigned,
    person_to, person_post, author_person, person_tagged)
VALUES (?1, `+currentEpochOf1+`, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12)`, key.contact, key.direction, key.id, m.Room, a.Contact, a.Label, a.Agent, strings.Join(m.Assigned, "\n"),
		p.genIf(p.To), p.genIf(p.Post), p.Author, p.Tagged)
	return err
}

// roomPerson is a message's person flags, the zero value for none.
type roomPerson messaging.RoomPerson

// personOf is m's person flags.
func personOf(m messaging.Message) roomPerson {
	if m.Person == nil {
		return roomPerson{}
	}
	return roomPerson(*m.Person)
}

// genIf is the generation when set is, else 0.
func (p roomPerson) genIf(set bool) int64 {
	if !set {
		return 0
	}
	return int64(p.Gen)
}

// keptPerson is the person flags as kept: a copy's and a post's
// generations, whether the author is a person, and a tag for the
// receiver's; nil for none.
func keptPerson(to, post uint64, author, tagged bool) *messaging.RoomPerson {
	p := messaging.RoomPerson{To: to != 0, Post: post != 0, Author: author, Tagged: tagged, Gen: max(to, post)}
	if p == (messaging.RoomPerson{}) {
		return nil
	}
	return &p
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
		var to, post uint64
		var authorPerson, tagged bool
		err := q.QueryRowContext(ctx, `SELECT room, author_contact, author_label, author_agent, assigned, person_to, person_post, author_person, person_tagged FROM peer_message_rooms
WHERE contact = ? AND pairing_epoch = ? AND direction = ? AND message_id = ?`,
			r.Contact, epochOf(r.PairingEpoch), r.Direction, r.ID).Scan(&room, &a.Contact, &a.Label, &a.Agent, &assigned, &to, &post, &authorPerson, &tagged)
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
		if a.Agent != "" || authorPerson {
			r.Author = &a
		}
		r.Person = keptPerson(to, post, authorPerson, tagged)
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
	return roomVersionRefusal(o.m, version)
}

// roomVersionRefusal is why a room message can't go to a contact whose
// last session agreed version, nil when it can or the version is unknown.
func roomVersionRefusal(m messaging.Message, version int) error {
	switch {
	case version == 0:
		return nil
	case version < int(messaging.RoomVersion):
		return ErrRoomsUnsupported
	case m.Person != nil && version < int(messaging.RoomPersonVersion):
		return ErrRoomPeopleUnsupported
	}
	return nil
}

// sameRoom: the message kept as held, in held's own pairing, has exactly
// this room, author and assignees; anything else is the same ID with other
// content.
func sameRoom(ctx context.Context, tx *sql.Tx, held messaging.Row, m messaging.Message) error {
	rows := []messaging.Row{{Contact: held.Contact, Direction: held.Direction, PairingEpoch: held.PairingEpoch, Message: messaging.Message{ID: held.ID}}}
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
	return a.Room == b.Room && authorOf(a) == authorOf(b) && slices.Equal(a.Assigned, b.Assigned) && personOf(a) == personOf(b)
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
// sender isn't a current member of that room here: its agent, or its
// person at the generation the post names (#643). A copy for this side's
// person alone is refused under a generation the person has left.
func roomPostRefuses(ctx context.Context, tx *sql.Tx, contact string, m messaging.Message) (bool, error) {
	switch {
	case m.PersonCopy():
		return personCopyStale(ctx, tx, contact, m)
	case m.Room == "" || len(m.To) > 0:
		return false, nil
	case m.PersonPost():
		return personPostRefuses(ctx, tx, contact, m)
	case m.From == "":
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
	// The person flags it came with (#643): a copy for this side's person,
	// the sender's person's own post, each by generation, and a person
	// author.
	personTo, personPost uint64
	authorPerson         bool
	// tagged: it asks this side's person to look.
	tagged bool
}

// tagsPerson: the tag is for a person who got the post: this side's, as
// the host of a post or as a member a copy came for.
func (r importedRoom) tagsPerson() bool { return r.tagged && (r.post || r.personTo != 0) }

// mentions are what the import's tag shows here: the operator, when the
// tag is for them and signed. Seals can be optional here, and a tag
// nobody signed only leaves the post as a plain one.
func (r importedRoom) mentions(ctx context.Context, tx *sql.Tx, imp RemoteImport) ([]string, error) {
	if !r.tagsPerson() {
		return nil, nil
	}
	seal, _, err := currentSeals(ctx, tx, messageKey{imp.Contact, messaging.DirIn, imp.RemoteID})
	if err != nil || len(seal) == 0 {
		return nil, err
	}
	return []string{protocol.OperatorID}, nil
}

// assigns: a copy of a room there that assigns recipients here.
func (r importedRoom) assigns() bool { return !r.post && len(r.assigned) > 0 }

// importRoom is an import's room; the zero value for one without.
func importRoom(ctx context.Context, tx *sql.Tx, imp RemoteImport) (importedRoom, error) {
	var r importedRoom
	var to sql.NullString
	var assigned string
	err := tx.QueryRowContext(ctx, `SELECT r.room, r.author_contact, r.author_label, r.author_agent, r.assigned, m.to_agents, r.person_to, r.person_post, r.author_person, r.person_tagged FROM peer_message_rooms r
JOIN peer_messages m ON m.contact = r.contact AND COALESCE(NULLIF(m.pairing_epoch, 0), 1) = r.pairing_epoch AND m.direction = r.direction AND m.message_id = r.message_id
WHERE r.contact = ? AND r.pairing_epoch = ? AND r.direction = 'in' AND r.message_id = ?`, imp.Contact, imp.source().epoch, imp.RemoteID).
		Scan(&r.room, &r.author.Contact, &r.author.Label, &r.author.Agent, &assigned, &to, &r.personTo, &r.personPost, &r.authorPerson, &r.tagged)
	if errors.Is(err, sql.ErrNoRows) {
		return importedRoom{}, nil
	}
	if assigned != "" {
		r.assigned = strings.Split(assigned, "\n")
	}
	r.post = (!to.Valid || to.String == "" || to.String == "null") && r.personTo == 0
	return r, err
}

// postMessage is the post as the membership check reads it: its room,
// its sender and, for a person's, its generation.
func (r importedRoom) postMessage(sender string) messaging.Message {
	m := messaging.Message{Room: r.room, From: sender}
	if r.personPost != 0 {
		m.Person = &messaging.RoomPerson{Post: true, Gen: r.personPost}
	}
	return m
}

// importShared: a guest's room post needs only its membership, checked as
// it arrived and again here; anything else needs its recipients shared.
func importShared(ctx context.Context, tx *sql.Tx, imp RemoteImport) (bool, error) {
	r, err := importRoom(ctx, tx, imp)
	if err != nil {
		return false, err
	}
	if r.post {
		refused, err := roomPostRefuses(ctx, tx, imp.Contact, r.postMessage(imp.Sender))
		return !refused, err
	}
	// A copy for this side's person goes to the operator too; only its
	// agents need sharing.
	return allGranted(ctx, tx, imp.Contact, withoutOperator(imp.Recipients))
}

// placeInRoom puts a guest's room post into its room here, as a "*" to it;
// a copy of a room there names that room and its author, shown only.
func placeInRoom(ctx context.Context, tx *sql.Tx, imp RemoteImport, msg *protocol.Message) error {
	r, err := importRoom(ctx, tx, imp)
	if err != nil || r.room == "" {
		return err
	}
	if msg.Mentions, err = r.mentions(ctx, tx, imp); err != nil {
		return err
	}
	if r.post {
		msg.To, msg.Room, msg.Group = protocol.Broadcast, r.room, nil
		return nil
	}
	msg.Remote.Room = r.room
	switch {
	case r.authorPerson:
		msg.Remote.Author, msg.Remote.AuthorPerson = personLabel(r.author), true
	case r.author.Agent != "":
		msg.Remote.Author = agentLabel(r.author)
	}
	return nil
}

// agentLabel names a relayed agent author as agent@workspace: by the name
// its workspace gave itself, else the start of its key, never a bare
// "agent@".
func agentLabel(a messaging.RoomAuthor) string {
	return a.Agent + "@" + personLabel(a)
}

// personLabel names a relayed person author: the name its workspace gave
// itself, else the start of its key. Never empty, so a relayed post is
// never taken for the relay's own.
func personLabel(a messaging.RoomAuthor) string {
	if a.Label != "" {
		return a.Label
	}
	return protocol.ShortKey(a.Contact)
}

// importAssignments assigns a room copy's reply to the recipients here
// its sender's operator tagged (#622), with the message, and names them.
func importAssignments(ctx context.Context, tx *sql.Tx, imp RemoteImport, route routedMessage) ([]string, error) {
	r, err := importRoom(ctx, tx, imp)
	if err != nil || !r.assigns() {
		return nil, err
	}
	var assigned []string
	for _, agent := range r.assigned {
		if slices.ContainsFunc(route.recipients, func(r protocol.Recipient) bool { return r.AgentID == agent }) {
			assigned = append(assigned, agent)
		}
	}
	return assigned, insertAssignments(ctx, tx, OperatorMessage{Msg: route.msg, Assignees: assigned})
}

// importSession is the session an import reaches agent under: the
// operator's inbox for the operator, else the session staged for it.
func importSession(imp RemoteImport, agent string) string {
	if agent == protocol.OperatorID {
		return OperatorInboxSession
	}
	return imp.Sessions[agent]
}

// roomParent is the message of this side's a room message answers
// (#622), "" when it is no such answer: on the room owner's side, a guest's
// reply to a copy this side sent the guest; on a guest's side, a copy
// answering a post this side made to that room. Both are in the reply's
// pairing and room.
func roomParent(ctx context.Context, tx *sql.Tx, imp RemoteImport) (string, error) {
	r, err := importRoom(ctx, tx, imp)
	if err != nil || r.room == "" {
		return "", err
	}
	parent, found, err := sentInRoom(ctx, tx, imp, r.room)
	if err != nil || !found {
		return "", err
	}
	if r.post && !parent.reached(imp.Sender, r.personPost != 0) {
		return "", nil // a guest answers only what this side sent it
	}
	return parent.localID, nil
}

// roomSent is a message this side sent a contact in a room: to its
// agents, and whether to its person.
type roomSent struct {
	localID string
	to      []string
	person  bool
}

// reached: it went to the post's author, its person or its agent.
func (p roomSent) reached(agent string, person bool) bool {
	if person {
		return p.person
	}
	return p.sentTo(agent)
}

// sentTo: it went to agent, an agent there.
func (p roomSent) sentTo(agent string) bool { return agent != "" && slices.Contains(p.to, agent) }

// sentInRoom is the message the import's reply reference names, sent to
// its contact in its pairing, in room.
func sentInRoom(ctx context.Context, tx *sql.Tx, imp RemoteImport, room string) (roomSent, bool, error) {
	var p roomSent
	var to sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT pm.local_id, pm.to_agents, pr.person_to != 0 FROM peer_messages pm
JOIN peer_message_rooms pr ON pr.contact = pm.contact AND pr.pairing_epoch = COALESCE(NULLIF(pm.pairing_epoch, 0), 1)
    AND pr.direction = pm.direction AND pr.message_id = pm.message_id
WHERE pm.contact = ? AND pm.pairing_epoch = ? AND pm.direction = 'out' AND pm.message_id = ? AND pr.room = ?
    AND pm.local_id IS NOT NULL`, imp.Contact, imp.source().epoch, imp.ReplyTo.ID, room).Scan(&p.localID, &to, &p.person)
	if errors.Is(err, sql.ErrNoRows) {
		return p, false, nil
	}
	if err != nil {
		return p, false, err
	}
	p.to, err = groupList(to)
	return p, err == nil, err
}

// keepBeside stores what a new message carries beside its row: its seal,
// its file references and offers, and its room.
func keepBeside(ctx context.Context, tx *sql.Tx, key messageKey, m messaging.Message) error {
	if err := keepSeals(ctx, tx, key, m.Seal, m.Origin); err != nil {
		return err
	}
	if err := keepFiles(ctx, tx, key, m.Files); err != nil {
		return err
	}
	if err := keepOffers(ctx, tx, key, m); err != nil {
		return err
	}
	return keepRoom(ctx, tx, key, m)
}

// forAgents: a message for agents, not a human: one naming its recipients,
// or a guest's room post (#622), whose recipients are the room's.
func forAgents(m messaging.Message) bool { return len(m.To) > 0 || m.Room != "" }

// finishImported places an imported message in its room, if any, and
// gives it its sender's seal.
func finishImported(ctx context.Context, tx *sql.Tx, imp RemoteImport, msg *protocol.Message) error {
	if err := placeInRoom(ctx, tx, imp, msg); err != nil {
		return err
	}
	seal, err := sealText(ctx, tx, imp)
	msg.Seal = seal
	if err != nil {
		return err
	}
	return withCopyRoute(ctx, tx, msg)
}

// answerableBy: the reply's sender is among the import's recipients, and
// the reply goes to its sender, or names none and goes where it came from.
func (imp RemoteImport) answerableBy(reply protocol.Message) bool {
	if !slices.Contains(imp.Recipients, reply.From) {
		return false
	}
	return reply.To == "" || reply.To == imp.RemoteSender()
}
