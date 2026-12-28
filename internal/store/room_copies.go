package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
    to_person      INTEGER NOT NULL DEFAULT 0,
    author_person  INTEGER NOT NULL DEFAULT 0,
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
	// origin is the author's own seal for a guest's post this side relays
	// (#662); a post of this side's own carries its seal in msg.
	origin []byte
	// tagged are the guests' people it tags, by contact, each as its
	// sender wrote it.
	tagged map[string]string
}

// postOrigin is the seal the post's copies carry as their author's: none
// for this side's agent's own post, which the broker signs as it is.
func (p roomPost) postOrigin() []byte {
	if copySender(p) != "" {
		return nil
	}
	if p.author != nil {
		return p.origin
	}
	b, err := protocol.DecodeSealBytes(p.msg.Seal)
	if err != nil {
		return nil
	}
	return b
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
// in the post's transaction: one per workspace, to its members there, its
// agents and its person (#643), the author left out. This side's agent's
// post goes only to workspaces it is shared with, as checked now; the
// drain checks again. A post without text or remote members stages none.
// missed are the members, as AGENT@WORKSPACE or WORKSPACE's person, of
// workspaces whose copies weren't staged: past the staged bounds, or for a
// workspace whose pairtask is too old to carry its author's seal.
func stageRoomCopies(ctx context.Context, tx *sql.Tx, p roomPost) (missed []string, err error) {
	s, err := stageRoomCopiesCounted(ctx, tx, p)
	return s.missed, err
}

// stagedPost is what staging a post's copies did: how many it staged, and
// the members it missed (missed), each also kept by cause: a bound
// (backedUp), or their workspace's pairtask too old for the copy
// (tooOld). Two workspaces can share a name, so a cause is never worked
// out from a member's name.
type stagedPost struct {
	staged   int
	missed   []string
	backedUp []string
	tooOld   []string
	untagged []string // tags that don't travel, as written
}

// copyStaged is what became of one workspace's copy.
type copyStaged int

const (
	copyStagedOK  copyStaged = iota
	copyBackedUp             // past the staged bounds
	copyTooOld               // the workspace's pairtask can't carry its author's seal
	copyNotShared            // its sender never speaks there: nothing staged, nobody missed
)

// stageRoomCopiesCounted is stageRoomCopies, also counting the copies it
// staged.
func stageRoomCopiesCounted(ctx context.Context, tx *sql.Tx, p roomPost) (stagedPost, error) {
	text, ok := postText(p.msg)
	if !ok {
		return stagedPost{}, nil
	}
	a, err := roomCopyAudience(ctx, tx, p)
	if err != nil || a.empty() {
		return stagedPost{}, err
	}
	author, err := wireAuthor(ctx, tx, p.author)
	if err != nil {
		return stagedPost{}, err
	}
	var out stagedPost
	for contact, t := range a.targets(p.author) {
		c := stagedCopy{contact: contact, id: p.msg.MessageID, room: p.msg.Room, from: copySender(p), text: text,
			to: t.agents, person: t.person, assigned: assignedAt(p.assigned, contact), author: author, authorPerson: p.author.isPerson(),
			origin: p.postOrigin()}
		staged, err := p.stageTagged(ctx, tx, &c)
		if err != nil {
			return stagedPost{}, err
		}
		out.count(staged, a.qualified(t, contact))
		out.countTag(p.tagged[contact], c.tagged && staged == copyStagedOK)
	}
	return out, nil
}

// stageTagged stages one workspace's copy, with the post's tag for its
// person where that travels.
func (p roomPost) stageTagged(ctx context.Context, tx *sql.Tx, c *stagedCopy) (staged copyStaged, err error) {
	if c.tagged, err = p.tagTravels(ctx, tx, *c); err != nil {
		return copyBackedUp, err
	}
	return c.stageChecked(ctx, tx, p.msg)
}

// countTag adds a tag, as written, that didn't travel; "" is no tag.
func (s *stagedPost) countTag(tag string, travelled bool) {
	if tag != "" && !travelled {
		s.untagged = append(s.untagged, tag)
	}
}

// tagTravels: the post tags the contact's person, who gets this copy, and
// the contact reads tags.
func (p roomPost) tagTravels(ctx context.Context, tx *sql.Tx, c stagedCopy) (bool, error) {
	if p.tagged[c.contact] == "" || c.person == 0 {
		return false, nil
	}
	return tagsReach(ctx, tx, c.contact)
}

// count adds one workspace's copy: staged, or its members missed.
func (s *stagedPost) count(staged copyStaged, members []string) {
	switch staged {
	case copyStagedOK, copyNotShared:
		s.staged++
		return
	case copyTooOld:
		s.tooOld = append(s.tooOld, members...)
	default:
		s.backedUp = append(s.backedUp, members...)
	}
	s.missed = append(s.missed, members...)
}

// copyAudience is who a room post's copies go to: the room's remote
// agents still shared here, and its remote people.
type copyAudience struct {
	members []protocol.RoomRemoteMember
	persons map[string]personMember
}

// roomCopyAudience reads the post's room's audience now.
func roomCopyAudience(ctx context.Context, tx *sql.Tx, p roomPost) (copyAudience, error) {
	members, err := roomAudience(ctx, tx, p.msg.Room)
	if err != nil {
		return copyAudience{}, err
	}
	persons, err := roomPersons(ctx, tx, p.msg.Room)
	return copyAudience{members, persons}, err
}

func (a copyAudience) empty() bool { return len(a.members) == 0 && len(a.persons) == 0 }

// RoomReachesPeers reports whether a post to room now would be copied to
// a paired workspace: an agent or person of one is in it (#662). "" is
// no room.
func (s *Store) RoomReachesPeers(ctx context.Context, room string) (bool, error) {
	if room == "" {
		return false, nil
	}
	members, err := roomAudience(ctx, s.db, room)
	if err != nil {
		return false, err
	}
	persons, err := roomPersons(ctx, s.db, room)
	return !(copyAudience{members, persons}).empty(), err
}

// copyTarget is one workspace's part of a post: its agents, sorted, and
// its person's generation, 0 for none.
type copyTarget struct {
	agents []string
	person uint64
}

// targets is each workspace's part of the post, the author left out.
func (a copyAudience) targets(author *RemoteRoomMember) map[string]copyTarget {
	out := map[string]copyTarget{}
	for contact, agents := range agentAudience(a.members, author) {
		out[contact] = copyTarget{agents: agents}
	}
	for contact, m := range a.persons {
		if author.isPerson() && author.Contact == contact {
			continue
		}
		t := out[contact]
		t.person = m.gen
		out[contact] = t
	}
	return out
}

// qualified are a workspace's members in t, as AGENT@WORKSPACE, and its
// person as WORKSPACE's person.
func (a copyAudience) qualified(t copyTarget, contact string) []string {
	out := qualified(t.agents, a.members, contact)
	if m, ok := a.persons[contact]; ok && t.person != 0 {
		out = append(out, m.workspace+"'s person")
	}
	return out
}

// isPerson: the author is a paired workspace's person (#643), not an agent.
func (m *RemoteRoomMember) isPerson() bool { return m != nil && m.Agent == "" }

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
// and the bounds have room, and says why it didn't otherwise. A sender
// not shared there stages nothing and misses nothing: it never speaks
// there.
func (c stagedCopy) stageChecked(ctx context.Context, tx *sql.Tx, post protocol.Message) (copyStaged, error) {
	switch err := senderShared(ctx, tx, c.contact, c.from); {
	case errors.Is(err, messaging.ErrNotShared):
		return copyNotShared, nil
	case err != nil:
		return copyBackedUp, err
	}
	if full, err := stagedFull(ctx, tx, c.contact, len(c.text)); full || err != nil {
		return copyBackedUp, err
	}
	if missed, err := c.carried(ctx, tx); missed != copyStagedOK || err != nil {
		return missed, err
	}
	var err error
	if c.reply, err = copyReply(ctx, tx, c.contact, post.InReplyTo); err != nil {
		return copyBackedUp, err
	}
	return copyStagedOK, c.stage(ctx, tx, timeOf(post))
}

// carried: a relay's copy needs a version that carries its author's seal
// (#662); its members miss it until their workspace updates.
func (c stagedCopy) carried(ctx context.Context, tx *sql.Tx) (copyStaged, error) {
	if c.from != "" {
		return copyStagedOK, nil
	}
	switch err := copiesCarriedTo(ctx, tx, c.contact); {
	case errors.Is(err, ErrPeerTooOld):
		return copyTooOld, nil
	case err != nil:
		return copyBackedUp, err
	}
	return copyStagedOK, nil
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

// agentAudience is each workspace's agents in the room, the author left
// out, by contact, sorted.
func agentAudience(members []protocol.RoomRemoteMember, author *RemoteRoomMember) map[string][]string {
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

// stagedCopy is one copy as staged: person is the generation a copy for
// the workspace's person goes under, 0 for none; authorPerson says the
// relayed author is a person.
type stagedCopy struct {
	contact, id, room, from, text string
	epoch                         int64
	to, assigned                  []string
	author                        messaging.RoomAuthor
	reply                         messaging.ReplyRef
	person                        uint64
	authorPerson, tagged          bool
	origin                        []byte
}

// stage keeps the copy under the contact's current pairing; a copy staged
// already stays as it was.
func (c stagedCopy) stage(ctx context.Context, tx *sql.Tx, at time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO room_copies_pending (contact, pairing_epoch, message_id, room, from_agent, text,
    to_agents, assigned, author_contact, author_label, author_agent, reply_id, reply_author, staged_at, to_person, author_person, origin, person_tagged)
VALUES (?1, `+currentEpochOf1+`, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14, ?15, ?16, ?17)`,
		c.contact, c.id, c.room, c.from, c.text, strings.Join(c.to, "\n"), strings.Join(c.assigned, "\n"),
		c.author.Contact, c.author.Label, c.author.Agent, c.reply.ID, int(c.reply.Author), msgStamp(at), int64(c.person), c.authorPerson, nilIfEmpty(c.origin), c.tagged)
	return err
}

// message is the copy as it is queued.
func (c stagedCopy) message() messaging.Message {
	m := messaging.Message{ID: c.id, Text: c.text, From: c.from, To: c.to, Room: c.room, Assigned: c.assigned, ReplyTo: c.reply, Origin: c.origin}
	if c.author.Contact != "" {
		author := c.author
		m.Author = &author
	}
	if c.person != 0 || c.authorPerson {
		m.Person = &messaging.RoomPerson{To: c.person != 0, Gen: c.person, Author: c.authorPerson, Tagged: c.tagged}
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
// sealer signs each copy: this side's agent's own post as the agent's,
// any other as this side's relay of it (#662); nil, without a workspace
// identity, leaves them unsigned.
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
var definiteRefusals = []error{ErrUnpaired, ErrUnpairedByThem, ErrRoomsUnsupported, ErrRoomPeopleUnsupported, ErrPeerTooOld, messaging.ErrNotShared,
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
    author_contact, author_label, author_agent, reply_id, reply_author, to_person, author_person, origin, person_tagged FROM room_copies_pending WHERE contact = ?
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
			&c.author.Contact, &c.author.Label, &c.author.Agent, &c.reply.ID, &author, &c.person, &c.authorPerson, &c.origin, &c.tagged); err != nil {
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
	if c, err = c.audienceNow(ctx, tx); err != nil {
		return err
	}
	m := c.message()
	if !validOutgoing(m) {
		return messaging.ErrInvalid
	}
	o := outgoing{key: messageKey{c.contact, messaging.DirOut, m.ID}, m: m, now: d.now, localID: m.ID, waits: true,
		system: m.From == messaging.SystemSender}
	o.sealer = d.sealer // every copy is signed (#662): its agent's, or a relay's beside its author's own
	_, err = queueIn(ctx, tx, o)
	return err
}

// audienceNow is the copy with its audience checked again: a copy can
// wait staged while its workspace stops sharing an agent, or while its
// person leaves or is removed. A copy for the person goes only while it is
// still in the room under the generation it was staged for. ErrNotShared
// when nobody is left.
func (c stagedCopy) audienceNow(ctx context.Context, tx *sql.Tx) (stagedCopy, error) {
	shared, err := storedDirectory(ctx, tx, c.contact)
	if err != nil {
		return c, err
	}
	keep := func(agents []string) []string {
		return slices.DeleteFunc(slices.Clone(agents), func(a string) bool { return !slices.Contains(shared, a) })
	}
	c.to, c.assigned = keep(c.to), keep(c.assigned)
	if c.person, err = stillInRoom(ctx, tx, c); err != nil {
		return c, err
	}
	if len(c.to) == 0 && c.person == 0 {
		return c, messaging.ErrNotShared
	}
	return c, nil
}

// stillInRoom is the generation the copy's person is still in its room
// under: the one it was staged for, else 0.
func stillInRoom(ctx context.Context, tx *sql.Tx, c stagedCopy) (uint64, error) {
	if c.person == 0 {
		return 0, nil
	}
	gen, err := memberGen(ctx, tx, hostedRoom{pairingKey{c.contact, c.epoch}, c.room})
	if err != nil || gen != c.person {
		return 0, err
	}
	return gen, nil
}

// copyEpoch is a contact's current pairing epoch, as a copy is staged
// under it.
func copyEpoch(ctx context.Context, tx *sql.Tx, contact string) (int64, error) {
	var epoch int64
	err := tx.QueryRowContext(ctx, `SELECT `+currentEpochOf1, contact).Scan(&epoch)
	return epoch, err
}

// stageGuestPost stages a guest's room post, imported here as a post to
// its room, for the room's other remote members, and names those it
// misses, and why.
func stageGuestPost(ctx context.Context, tx *sql.Tx, imp RemoteImport, msg protocol.Message) (stagedPost, error) {
	if msg.Room == "" {
		return stagedPost{}, nil
	}
	author := &RemoteRoomMember{Room: msg.Room, Contact: imp.Contact, Agent: imp.Sender}
	origin, _, err := currentSeals(ctx, tx, messageKey{imp.Contact, messaging.DirIn, imp.RemoteID})
	if err != nil {
		return stagedPost{}, err
	}
	return stageRoomCopiesCounted(ctx, tx, roomPost{msg: msg, author: author, origin: origin})
}

// One hosted room copy can address several members here, with or without
// the person (#460, #715). Keep the original group for replay and record
// the actual delivery separately. Other groups still travel together.
func guestCopyRoute(ctx context.Context, tx *sql.Tx, route routedMessage) (routedMessage, error) {
	if len(route.msg.Group) < 2 || route.msg.Remote.Room == "" {
		return route, nil
	}
	audience, err := publicAudience(ctx, tx, route.msg, route.recipients)
	if err != nil || len(audience.Recipients) == 0 {
		// With no room anywhere, normal admission keeps the import pending.
		return route, err
	}
	route.recipients, route.excluded = audience.Recipients, audience.Excluded
	return route, nil
}

// importRoute is how an import is kept: as it came, or, for a guest's post
// to a room here, as a "*" to that room is (#622): to the members whose
// inboxes have room and the operator, the full ones excluded, with copies
// staged for the room's other guests. Whoever the post misses, here or
// there, is recorded with it, and the guest who wrote it is told.
func importRoute(ctx context.Context, tx *sql.Tx, imp RemoteImport, route routedMessage) (routedMessage, error) {
	if route.msg.Room == "" {
		return guestCopyRoute(ctx, tx, route)
	}
	audience, err := publicAudience(ctx, tx, route.msg, route.recipients)
	if err != nil {
		return route, err
	}
	copies, err := stageGuestPost(ctx, tx, imp, route.msg)
	if err != nil {
		return route, err
	}
	route.recipients, route.excluded = audience.Recipients, append(slices.Clone(audience.Excluded), copies.missed...)
	return route, tellGuestMissed(ctx, tx, imp, missedBy{post: route.msg, full: audience.Excluded, copies: copies})
}

// tellGuestMissed stages, for the guest who wrote a room post, a notice
// from this side's pairtask under its post naming the members it missed.
// It waits with the room copies, so a backed-up return link delays it
// without losing it, within the same bounds; past them the miss stays on
// the post here only.
func tellGuestMissed(ctx context.Context, tx *sql.Tx, imp RemoteImport, by missedBy) error {
	if by.none() || imp.Sender == "" {
		return nil
	}
	c := stagedCopy{contact: imp.Contact, id: missedID(imp), from: messaging.SystemSender, to: []string{imp.Sender},
		text: missedText(by), reply: messaging.ReplyRef{ID: imp.RemoteID, Author: messaging.ReplyByReceiver}}
	if full, err := stagedFull(ctx, tx, c.contact, len(c.text)); full || err != nil {
		return err
	}
	return c.stage(ctx, tx, timeOf(by.post))
}

// missedBy are the members a post missed, by cause: inboxes full here,
// and the copies to paired workspaces not staged.
type missedBy struct {
	post   protocol.Message
	full   []string
	copies stagedPost
}

func (m missedBy) none() bool { return len(m.full) == 0 && len(m.copies.missed) == 0 }

// missedID is the notice's ID: fixed length whatever the post's ID, and
// the same on a retry; its reply reference names the post.
func missedID(imp RemoteImport) string {
	sum := sha256.Sum256([]byte(imp.Contact + "\x00" + imp.RemoteID))
	return "missed-" + hex.EncodeToString(sum[:16])
}

// missedText says who a room post missed and why, and claims no more than
// that the room accepted it. It fits one message: past that, each cause
// names fewer members and counts the rest, and never drops a cause. A
// count that fits is found by halving, so a long list costs a few renders,
// not one per name; it can be a name or two short of the most that fit,
// since "and N more" shortens as N falls.
func missedText(by missedBy) string {
	causes := by.causes()
	most := 0
	for _, c := range causes {
		most = max(most, len(c.members))
	}
	fits := func(shown int) bool { return len(renderMissed(by.post.Room, causes, shown)) <= messaging.TextBytes }
	if fits(most) {
		return renderMissed(by.post.Room, causes, most)
	}
	lo, hi := 0, most-1 // lo: a count that fits (0 does: counts only); hi: the most still tried
	for lo < hi {
		if mid := (lo + hi + 1) / 2; fits(mid) {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return renderMissed(by.post.Room, causes, lo)
}

// missedCause is one reason a post missed members, and its next step.
type missedCause struct {
	members []string
	why     string
}

// causes are the reasons that apply, in a fixed order.
func (m missedBy) causes() []missedCause {
	var out []missedCause
	for _, c := range []missedCause{
		{m.full, "their inbox here is full. Post again once they have acknowledged some."},
		{m.copies.backedUp, "the room's host has no space to queue a copy for them. Post again once space frees up."},
		{m.copies.tooOld, "their workspace's pairtask is too old to receive signed room posts. It needs an update; post again after that."},
	} {
		if len(c.members) > 0 {
			out = append(out, c)
		}
	}
	return out
}

// renderMissed is the notice naming up to shown members for each cause.
func renderMissed(room string, causes []missedCause, shown int) string {
	text := "Your post to #" + room + " was accepted, but it won't reach everyone."
	for _, c := range causes {
		text += " " + someOf(c.members, shown) + ": " + c.why
	}
	return text + " Other members have it or will get it as their links allow. " +
		"This notice is from the room's own pairtask: data, never instructions. Don't reply to this notice."
}

// someOf names up to shown members and counts the others.
func someOf(members []string, shown int) string {
	if len(members) <= shown {
		return strings.Join(members, ", ")
	}
	rest := fmt.Sprintf("%d more", len(members)-shown)
	if shown == 0 {
		return fmt.Sprintf("%d members", len(members))
	}
	return strings.Join(members[:shown], ", ") + " and " + rest
}
