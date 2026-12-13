package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Room copies (#622): a room post the room owner hands on to its remote
// members, one copy per workspace. Each copy is staged here in the post's
// own transaction, with its audience, author, assignees, parent and the
// pairing it was staged under frozen, so a crash, a full outbox or a pause
// never loses one. A drain then moves staged copies into their outboxes,
// oldest first: a full outbox leaves that workspace's copies staged for a
// later drain, and a definite refusal (the pairing ended, the sender is no
// longer shared there, its pairtask predates rooms) drops the copy and
// says why. A copy is queued under the post's ID, so it never doubles.

const roomCopiesSchema = `
CREATE TABLE IF NOT EXISTS room_copies_pending (
    contact        TEXT NOT NULL,
    pairing_epoch  INTEGER NOT NULL,
    message_id     TEXT NOT NULL,
    room           TEXT NOT NULL,
    from_agent     TEXT NOT NULL DEFAULT '',
    text           TEXT NOT NULL,
    to_agents      TEXT NOT NULL,
    assigned       TEXT NOT NULL DEFAULT '',
    author_contact TEXT NOT NULL DEFAULT '',
    author_label   TEXT NOT NULL DEFAULT '',
    author_agent   TEXT NOT NULL DEFAULT '',
    reply_id       TEXT NOT NULL DEFAULT '',
    reply_author   INTEGER NOT NULL DEFAULT 0,
    staged_at      TEXT NOT NULL,
    PRIMARY KEY (contact, message_id)
);
`

// roomPost is a post to a room here that goes on to its remote members.
type roomPost struct {
	msg protocol.Message
	// author is the guest who wrote it, nil for this side's own post.
	author *RemoteRoomMember
	// assigned are the remote members its tags assign.
	assigned []RemoteRoomMember
}

// stageRoomCopies stages the post's copies for its room's remote members,
// in the post's transaction: one per workspace, to its members there, the
// author left out. A post without text or remote members stages none.
func stageRoomCopies(ctx context.Context, tx *sql.Tx, p roomPost) error {
	text, ok := postText(p.msg)
	if !ok {
		return nil
	}
	members, err := currentRemoteMembersIn(ctx, tx, p.msg.Room, -1)
	if err != nil || len(members) == 0 {
		return err
	}
	author, err := wireAuthor(ctx, tx, p.author)
	if err != nil {
		return err
	}
	for contact, to := range copyAudience(members, p.author) {
		c := stagedCopy{contact: contact, id: p.msg.MessageID, room: p.msg.Room, from: copySender(p), text: text,
			to: to, assigned: assignedAt(p.assigned, contact), author: author}
		if c.reply, err = copyReply(ctx, tx, contact, p.msg.InReplyTo); err != nil {
			return err
		}
		if err := c.stage(ctx, tx, timeOf(p.msg)); err != nil {
			return err
		}
	}
	return nil
}

// postText is a room post's text; false for none.
func postText(msg protocol.Message) (string, bool) {
	if msg.Room == "" {
		return "", false
	}
	var p struct {
		Text *string `json:"text"`
	}
	if json.Unmarshal(msg.Payload, &p) != nil || p.Text == nil {
		return "", false
	}
	return *p.Text, true
}

// copySender is who a copy goes as: this side's agent for its own post;
// this side's operator ("") for its own post or a guest's relayed one.
func copySender(p roomPost) string {
	if p.author != nil || p.msg.From == protocol.OperatorID {
		return ""
	}
	return p.msg.From
}

// timeOf is when the post was made.
func timeOf(msg protocol.Message) time.Time {
	if msg.TS != nil {
		return *msg.TS
	}
	return time.Now().UTC()
}

// wireAuthor is a guest author as the wire names it, with the name its
// workspace gave itself; the zero value for this side's own post.
func wireAuthor(ctx context.Context, tx *sql.Tx, author *RemoteRoomMember) (messaging.RoomAuthor, error) {
	if author == nil {
		return messaging.RoomAuthor{}, nil
	}
	label, err := contactLabel(ctx, tx, author.Contact)
	return messaging.RoomAuthor{Contact: author.Contact, Label: label, Agent: author.Agent}, err
}

// copyAudience is each workspace's members of the room, the author left
// out, by contact, sorted.
func copyAudience(members []protocol.RoomRemoteMember, author *RemoteRoomMember) map[string][]string {
	out := map[string][]string{}
	for _, m := range members {
		if !isAuthor(author, m) {
			out[m.Contact] = append(out[m.Contact], m.Agent)
		}
	}
	for _, to := range out {
		slices.Sort(to)
	}
	return out
}

// isAuthor: member m wrote the post.
func isAuthor(author *RemoteRoomMember, m protocol.RoomRemoteMember) bool {
	return author != nil && author.Contact == m.Contact && author.Agent == m.Agent
}

// assignedAt are the assigned members of one workspace, sorted.
func assignedAt(assigned []RemoteRoomMember, contact string) []string {
	var agents []string
	for _, m := range assigned {
		if m.Contact == contact {
			agents = append(agents, m.Agent)
		}
	}
	slices.Sort(agents)
	return slices.Compact(agents)
}

// copyReply is the parent a copy answers, as that workspace knows it: a
// message it sent here by its own ID, else this side's message by this
// side's ID, which it knows if it got that post's copy. None for no parent.
func copyReply(ctx context.Context, tx *sql.Tx, contact, parent string) (messaging.ReplyRef, error) {
	if parent == "" {
		return messaging.ReplyRef{}, nil
	}
	var remoteID string
	err := tx.QueryRowContext(ctx, `SELECT remote_id FROM remote_imports WHERE contact = ?1 AND local_id = ?2
    AND pairing_epoch = `+currentEpochOf1, contact, parent).Scan(&remoteID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return messaging.ReplyRef{ID: parent, Author: messaging.ReplyBySender}, nil
	case err != nil:
		return messaging.ReplyRef{}, err
	}
	return messaging.ReplyRef{ID: remoteID, Author: messaging.ReplyByReceiver}, nil
}

// stagedCopy is one copy as staged.
type stagedCopy struct {
	contact, id, room, from, text string
	epoch                         int64
	to, assigned                  []string
	author                        messaging.RoomAuthor
	reply                         messaging.ReplyRef
}

// stage keeps the copy under the contact's current pairing; a copy staged
// already stays as it was.
func (c stagedCopy) stage(ctx context.Context, tx *sql.Tx, at time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO room_copies_pending (contact, pairing_epoch, message_id, room, from_agent, text,
    to_agents, assigned, author_contact, author_label, author_agent, reply_id, reply_author, staged_at)
VALUES (?1, `+currentEpochOf1+`, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13)`,
		c.contact, c.id, c.room, c.from, c.text, strings.Join(c.to, "\n"), strings.Join(c.assigned, "\n"),
		c.author.Contact, c.author.Label, c.author.Agent, c.reply.ID, int(c.reply.Author), msgStamp(at))
	return err
}

// message is the copy as it is queued.
func (c stagedCopy) message() messaging.Message {
	m := messaging.Message{ID: c.id, Text: c.text, From: c.from, To: c.to, Room: c.room, Assigned: c.assigned, ReplyTo: c.reply}
	if c.author.Agent != "" {
		author := c.author
		m.Author = &author
	}
	return m
}

// RoomCopyDrop is a copy dropped for good, and why.
type RoomCopyDrop struct {
	Contact, MessageID string
	Reason             error
}

// RoomCopyDrain is what a drain did: the workspaces that got a copy, to
// sync now, and the copies dropped.
type RoomCopyDrain struct {
	Queued  []string
	Dropped []RoomCopyDrop
}

// DrainRoomCopies moves staged copies into their outboxes, oldest first.
// sealer signs a copy of this side's agent's own post; nil leaves copies
// unsigned, as operator and relayed posts always are.
func (s *Store) DrainRoomCopies(ctx context.Context, sealer PeerSealer, now time.Time) (RoomCopyDrain, error) {
	staged, err := s.stagedCopies(ctx)
	if err != nil {
		return RoomCopyDrain{}, err
	}
	var out RoomCopyDrain
	full := map[string]bool{}
	for _, c := range staged {
		if full[c.contact] {
			continue // that outbox is full: its later copies wait behind it
		}
		err := s.drainCopy(ctx, c, sealer, now)
		switch {
		case err == nil:
			out.Queued = appendOnce(out.Queued, c.contact)
		case errors.Is(err, messaging.ErrOutboxFull):
			full[c.contact] = true
		case definiteRefusal(err):
			out.Dropped = append(out.Dropped, RoomCopyDrop{c.contact, c.id, err})
		default:
			return out, err
		}
	}
	return out, nil
}

// appendOnce appends s unless list has it.
func appendOnce(list []string, s string) []string {
	if slices.Contains(list, s) {
		return list
	}
	return append(list, s)
}

// definiteRefusals end a copy: it can never be queued.
var definiteRefusals = []error{ErrUnpaired, ErrUnpairedByThem, ErrRoomsUnsupported, messaging.ErrNotShared,
	messaging.ErrUnknownContact, messaging.ErrInvalid, messaging.ErrConflict, errCopyStale}

// errCopyStale is a copy staged under a pairing that has since ended.
var errCopyStale = errors.New("the pairing the copy was staged under has ended")

func definiteRefusal(err error) bool {
	return slices.ContainsFunc(definiteRefusals, func(d error) bool { return errors.Is(err, d) })
}

// stagedCopies are the staged copies, oldest first.
func (s *Store) stagedCopies(ctx context.Context) ([]stagedCopy, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT contact, pairing_epoch, message_id, room, from_agent, text, to_agents, assigned,
    author_contact, author_label, author_agent, reply_id, reply_author FROM room_copies_pending ORDER BY staged_at, rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []stagedCopy
	for rows.Next() {
		var c stagedCopy
		var to, assigned string
		var author int
		if err := rows.Scan(&c.contact, &c.epoch, &c.id, &c.room, &c.from, &c.text, &to, &assigned,
			&c.author.Contact, &c.author.Label, &c.author.Agent, &c.reply.ID, &author); err != nil {
			return nil, err
		}
		c.to, c.assigned, c.reply.Author = splitList(to), splitList(assigned), byte(author)
		out = append(out, c)
	}
	return out, rows.Err()
}

// splitList is a newline-joined list; none for "".
func splitList(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// drainCopy queues one staged copy and unstages it, in one transaction; a
// definite refusal unstages it too. Any other error leaves it staged.
func (s *Store) drainCopy(ctx context.Context, c stagedCopy, sealer PeerSealer, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	refusal := queueCopy(ctx, tx, c, sealer, now)
	if refusal != nil && !definiteRefusal(refusal) {
		return refusal
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM room_copies_pending WHERE contact = ? AND message_id = ?`, c.contact, c.id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return refusal
}

// queueCopy queues the copy under the pairing it was staged under. A
// paused contact keeps it queued for after it resumes.
func queueCopy(ctx context.Context, tx *sql.Tx, c stagedCopy, sealer PeerSealer, now time.Time) error {
	epoch, err := copyEpoch(ctx, tx, c.contact)
	if err != nil {
		return err
	}
	if epoch != c.epoch {
		return errCopyStale
	}
	m := c.message()
	if !validOutgoing(m) {
		return messaging.ErrInvalid
	}
	o := outgoing{key: messageKey{c.contact, messaging.DirOut, m.ID}, m: m, now: now, localID: m.ID, waits: true}
	if m.From != "" && m.Author == nil {
		o.sealer = sealer // the broker key signs only for this side's agents
	}
	_, err = queueIn(ctx, tx, o)
	return err
}

// copyEpoch is a contact's current pairing epoch, as a copy is staged
// under it.
func copyEpoch(ctx context.Context, tx *sql.Tx, contact string) (int64, error) {
	var epoch int64
	err := tx.QueryRowContext(ctx, `SELECT `+currentEpochOf1, contact).Scan(&epoch)
	return epoch, err
}

// stageGuestPost stages a guest's room post, imported here as a post to
// its room, for the room's other remote members.
func stageGuestPost(ctx context.Context, tx *sql.Tx, imp RemoteImport, msg protocol.Message) error {
	if msg.Room == "" {
		return nil
	}
	author := &RemoteRoomMember{Room: msg.Room, Contact: imp.Contact, Agent: imp.Sender}
	return stageRoomCopies(ctx, tx, roomPost{msg: msg, author: author})
}
