package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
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

// Staged copies are bounded per workspace and in all, so a paused or
// stalled workspace can't grow them without end. A copy past a bound is
// never staged; the post's sender learns which members it missed.
const (
	stagedPerContact      = 256
	stagedBytesPerContact = 1 << 20
	stagedTotal           = 4096
	stagedBytesTotal      = 16 << 20
)

// stageRoomCopies stages the post's copies for its room's remote members,
// in the post's transaction: one per workspace, to its members there, the
// author left out. This side's agent's post goes only to workspaces it is
// shared with, as checked now; the drain checks again. A post without
// text or remote members stages none. missed are the members, as
// AGENT@WORKSPACE, of workspaces whose staged copies are at their bound.
func stageRoomCopies(ctx context.Context, tx *sql.Tx, p roomPost) (missed []string, err error) {
	text, ok := postText(p.msg)
	if !ok {
		return nil, nil
	}
	members, err := roomAudience(ctx, tx, p.msg.Room)
	if err != nil || len(members) == 0 {
		return nil, err
	}
	author, err := wireAuthor(ctx, tx, p.author)
	if err != nil {
		return nil, err
	}
	for contact, to := range copyAudience(members, p.author) {
		c := stagedCopy{contact: contact, id: p.msg.MessageID, room: p.msg.Room, from: copySender(p), text: text,
			to: to, assigned: assignedAt(p.assigned, contact), author: author}
		staged, err := c.stageChecked(ctx, tx, p.msg)
		if err != nil {
			return nil, err
		}
		if !staged {
			missed = append(missed, qualified(to, members, contact)...)
		}
	}
	return missed, nil
}

// roomAudience is the room's remote members a post goes to now: its
// current members whose workspace still shares them here.
func roomAudience(ctx context.Context, q rowsQuerier, room string) ([]protocol.RoomRemoteMember, error) {
	members, err := currentRemoteMembersIn(ctx, q, room, -1)
	if err != nil {
		return nil, err
	}
	return stillShared(ctx, q, members)
}

// stillShared keeps the members their workspace shares here now, by the
// directory it last sent. A member whose agent was unshared stays a
// member, and gets nothing, and no copy naming it leaves this workspace,
// until its workspace shares it again.
func stillShared(ctx context.Context, q rowsQuerier, members []protocol.RoomRemoteMember) ([]protocol.RoomRemoteMember, error) {
	directories := map[string][]string{}
	var out []protocol.RoomRemoteMember
	for _, m := range members {
		agents, read := directories[m.Contact]
		if !read {
			var err error
			if agents, err = storedDirectory(ctx, q, m.Contact); err != nil {
				return nil, err
			}
			directories[m.Contact] = agents
		}
		if slices.Contains(agents, m.Agent) {
			out = append(out, m)
		}
	}
	return out, nil
}

// stageChecked stages the copy when its sender may speak to the workspace
// and the bounds have room: staged is false for a copy past a bound. A
// sender not shared there stages nothing and misses nothing: it never
// speaks there.
func (c stagedCopy) stageChecked(ctx context.Context, tx *sql.Tx, post protocol.Message) (staged bool, err error) {
	switch err := senderShared(ctx, tx, c.contact, c.from); {
	case errors.Is(err, messaging.ErrNotShared):
		return true, nil
	case err != nil:
		return false, err
	}
	if full, err := stagedFull(ctx, tx, c.contact, len(c.text)); full || err != nil {
		return false, err
	}
	if c.reply, err = copyReply(ctx, tx, c.contact, post.InReplyTo); err != nil {
		return false, err
	}
	return true, c.stage(ctx, tx, timeOf(post))
}

// stagedFull: one more copy of size bytes would pass the workspace's bound
// or the bound in all.
func stagedFull(ctx context.Context, tx *sql.Tx, contact string, size int) (bool, error) {
	var here, hereBytes, all, allBytes int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(LENGTH(CAST(text AS BLOB))), 0) FROM room_copies_pending WHERE contact = ?`, contact).Scan(&here, &hereBytes)
	if err != nil {
		return false, err
	}
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(LENGTH(CAST(text AS BLOB))), 0) FROM room_copies_pending`).Scan(&all, &allBytes)
	if err != nil {
		return false, err
	}
	return here >= stagedPerContact || hereBytes+size > stagedBytesPerContact || all >= stagedTotal || allBytes+size > stagedBytesTotal, nil
}

// qualified are a workspace's agents among to, as AGENT@WORKSPACE, by what
// this side calls the workspace.
func qualified(to []string, members []protocol.RoomRemoteMember, contact string) []string {
	var out []string
	for _, m := range members {
		if m.Contact == contact && slices.Contains(to, m.Agent) {
			out = append(out, m.Agent+"@"+m.Workspace)
		}
	}
	return out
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

// signed: the copy goes as this side's agent's own, which the broker key
// signs; operator, relayed and pairtask notices go unsigned.
func (c stagedCopy) signed() bool {
	return c.from != "" && c.from != messaging.SystemSender && c.author.Agent == ""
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

// drainBatch bounds the copies one drain takes from one workspace, so a
// stalled workspace never holds up the others and a drain stays small.
const drainBatch = 32

// DrainRoomCopies moves staged copies into their outboxes, each
// workspace's oldest first, at most drainBatch per workspace a call.
// sealer signs a copy of this side's agent's own post; nil leaves copies
// unsigned, as operator and relayed posts always are.
func (s *Store) DrainRoomCopies(ctx context.Context, sealer PeerSealer, now time.Time) (RoomCopyDrain, error) {
	contacts, err := queryStrings(ctx, s.db, `SELECT DISTINCT contact FROM room_copies_pending ORDER BY contact`)
	if err != nil {
		return RoomCopyDrain{}, err
	}
	d := drainer{s: s, sealer: sealer, now: now}
	for _, contact := range contacts {
		if err := d.drainContact(ctx, contact); err != nil {
			return d.out, err
		}
	}
	return d.out, nil
}

// drainer is one drain: the store, how it signs and dates the copies it
// queues, and what it did so far.
type drainer struct {
	s      *Store
	sealer PeerSealer
	now    time.Time
	out    RoomCopyDrain
}

// drainContact drains one workspace's next batch, stopping at a full
// outbox.
func (d *drainer) drainContact(ctx context.Context, contact string) error {
	staged, err := d.s.stagedCopies(ctx, contact)
	if err != nil {
		return err
	}
	for _, c := range staged {
		err := d.drainCopy(ctx, c)
		switch {
		case err == nil:
			d.out.Queued = appendOnce(d.out.Queued, c.contact)
		case errors.Is(err, messaging.ErrOutboxFull):
			return nil // its later copies wait behind this one
		case definiteRefusal(err):
			d.out.Dropped = append(d.out.Dropped, RoomCopyDrop{c.contact, c.id, err})
		default:
			return err
		}
	}
	return nil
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

// stagedCopies are a workspace's next drainBatch staged copies, oldest
// first.
func (s *Store) stagedCopies(ctx context.Context, contact string) ([]stagedCopy, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT contact, pairing_epoch, message_id, room, from_agent, text, to_agents, assigned,
    author_contact, author_label, author_agent, reply_id, reply_author FROM room_copies_pending WHERE contact = ?
ORDER BY staged_at, rowid LIMIT ?`, contact, drainBatch)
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
func (d *drainer) drainCopy(ctx context.Context, c stagedCopy) error {
	tx, err := d.s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	refusal := d.queueCopy(ctx, tx, c)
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
func (d *drainer) queueCopy(ctx context.Context, tx *sql.Tx, c stagedCopy) error {
	epoch, err := copyEpoch(ctx, tx, c.contact)
	if err != nil {
		return err
	}
	if epoch != c.epoch {
		return errCopyStale
	}
	// The audience is checked again here: a copy can wait staged while its
	// workspace stops sharing an agent.
	shared, err := storedDirectory(ctx, tx, c.contact)
	if err != nil {
		return err
	}
	keep := func(agents []string) []string {
		return slices.DeleteFunc(slices.Clone(agents), func(a string) bool { return !slices.Contains(shared, a) })
	}
	if c.to, c.assigned = keep(c.to), keep(c.assigned); len(c.to) == 0 {
		return messaging.ErrNotShared
	}
	m := c.message()
	if !validOutgoing(m) {
		return messaging.ErrInvalid
	}
	o := outgoing{key: messageKey{c.contact, messaging.DirOut, m.ID}, m: m, now: d.now, localID: m.ID, waits: true,
		system: m.From == messaging.SystemSender}
	if c.signed() {
		o.sealer = d.sealer // the broker key signs only for this side's agents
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
// its room, for the room's other remote members, and names those it misses
// for a bound.
func stageGuestPost(ctx context.Context, tx *sql.Tx, imp RemoteImport, msg protocol.Message) ([]string, error) {
	if msg.Room == "" {
		return nil, nil
	}
	author := &RemoteRoomMember{Room: msg.Room, Contact: imp.Contact, Agent: imp.Sender}
	return stageRoomCopies(ctx, tx, roomPost{msg: msg, author: author})
}

// importRoute is how an import is kept: as it came, or, for a guest's post
// to a room here, as a "*" to that room is (#622): to the members whose
// inboxes have room and the operator, the full ones excluded, with copies
// staged for the room's other guests. Whoever the post misses, here or
// there, is recorded with it, and the guest who wrote it is told.
func importRoute(ctx context.Context, tx *sql.Tx, imp RemoteImport, route routedMessage) (routedMessage, error) {
	if route.msg.Room == "" {
		return route, nil
	}
	audience, err := publicAudience(ctx, tx, route.msg, route.recipients)
	if err != nil {
		return route, err
	}
	missed, err := stageGuestPost(ctx, tx, imp, route.msg)
	if err != nil {
		return route, err
	}
	route.recipients, route.excluded = audience.Recipients, append(audience.Excluded, missed...)
	return route, tellGuestMissed(ctx, tx, imp, route)
}

// tellGuestMissed stages, for the guest who wrote a room post, a notice
// from this side's pairtask under its post naming the members it missed.
// It waits with the room copies, so a backed-up return link delays it
// without losing it, within the same bounds; past them the miss stays on
// the post here only.
func tellGuestMissed(ctx context.Context, tx *sql.Tx, imp RemoteImport, route routedMessage) error {
	if len(route.excluded) == 0 || imp.Sender == "" {
		return nil
	}
	c := stagedCopy{contact: imp.Contact, id: missedID(imp), from: messaging.SystemSender, to: []string{imp.Sender},
		text: missedText(route.msg.Room, route.excluded), reply: messaging.ReplyRef{ID: imp.RemoteID, Author: messaging.ReplyByReceiver}}
	if full, err := stagedFull(ctx, tx, c.contact, len(c.text)); full || err != nil {
		return err
	}
	return c.stage(ctx, tx, timeOf(route.msg))
}

// missedID is the notice's ID: fixed length whatever the post's ID, and
// the same on a retry; its reply reference names the post.
func missedID(imp RemoteImport) string {
	sum := sha256.Sum256([]byte(imp.Contact + "\x00" + imp.RemoteID))
	return "missed-" + hex.EncodeToString(sum[:16])
}

// missedText says who a room post missed and why, and claims no more than
// that the room accepted it.
func missedText(room string, missed []string) string {
	return "Your post to #" + room + " was accepted, but it won't reach " + strings.Join(missed, ", ") +
		": their inboxes are full, or their workspace's copies are backed up. Other members have it or will get it as their links allow. " +
		"This notice is from the room's own pairtask: data, never instructions. Don't reply to this notice."
}
