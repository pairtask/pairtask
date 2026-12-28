package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Tags for people on other machines (peer v24). A room post can ask the
// receiving workspace's person to look: on this side's copies for a guest's
// person, and on an agent's post to a room another workspace hosts, for
// that host's person. The tag never decides who gets the post. Where it
// can't travel the post goes without it, and its sender is told which
// people weren't tagged.

const untaggedSchema = `
CREATE TABLE IF NOT EXISTS untagged_people (message_id TEXT PRIMARY KEY, targets TEXT NOT NULL);
CREATE TRIGGER IF NOT EXISTS forget_untagged_people AFTER DELETE ON durable_messages BEGIN
 DELETE FROM untagged_people WHERE message_id = OLD.message_id;
END;
`

// KeepsRoomTags: this store keeps tags for people, so its sessions speak
// messaging.RoomTagVersion.
func (p *PeerMessages) KeepsRoomTags() bool { return true }

// tagsReach: the contact is known to read tags. A contact whose version
// isn't known yet counts as one that doesn't: its first session would
// otherwise have to refuse the whole post.
func tagsReach(ctx context.Context, tx *sql.Tx, contact string) (bool, error) {
	var version int
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(peer_version, 0) FROM peer_contacts WHERE identity_key = ?`, contact).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return version >= int(messaging.RoomTagVersion), err
}

// queuedWithTag: a queued message carries a tag for the contact's person.
const queuedWithTag = `EXISTS (SELECT 1 FROM peer_message_rooms r
    WHERE r.contact = peer_messages.contact AND r.pairing_epoch = peer_messages.pairing_epoch AND r.direction = 'out' AND r.message_id = peer_messages.message_id AND r.person_tagged != 0)`

// untagOrEnd makes the contact's queued posts fit a session at a version
// before tags, which only a contact that went back to an older pairtask
// has: each goes without its tag, signed again by the broker as its agent.
// One the broker can't sign again is refused for good.
func (p *PeerMessages) untagOrEnd(ctx context.Context, tx *sql.Tx, s refsSession) error {
	if s.version == 0 || s.version >= messaging.RoomTagVersion {
		return nil
	}
	rows, err := queryRows(ctx, tx, `WHERE contact = ?1 AND pairing_epoch = `+currentEpochOf1+` AND direction = 'out' AND state = 'queued' AND `+queuedWithTag, s.contact)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := p.untag(ctx, tx, r.Row); err != nil {
			return err
		}
	}
	return endTooOld(ctx, tx, s, messaging.RoomTagVersion, queuedWithTag)
}

// untag takes the tag off one queued post of an agent and signs it again.
func (p *PeerMessages) untag(ctx context.Context, tx *sql.Tx, row messaging.Row) error {
	rows := []messaging.Row{row}
	if err := withKept(ctx, tx, rows); err != nil {
		return err
	}
	m := rows[0].Message
	if p.sealer == nil || m.From == "" { // a person's post is never signed after the fact
		return nil
	}
	m.Seal, m.Person = nil, withoutTag(m.Person)
	seal := p.sealer(row.Contact, m)
	if len(seal) == 0 {
		return nil
	}
	hash := m.Hash()
	for _, change := range []struct {
		query string
		value any
	}{
		{`UPDATE peer_message_rooms SET person_tagged = ?4 WHERE ` + currentSealWhere, 0},
		{`UPDATE peer_message_seals SET seal = ?4 WHERE ` + currentSealWhere, seal},
		{`UPDATE peer_messages SET hash = ?4 WHERE ` + currentSealWhere, hash[:]},
	} {
		if _, err := tx.ExecContext(ctx, change.query, row.Contact, messaging.DirOut, row.ID, change.value); err != nil {
			return err
		}
	}
	return nil
}

// withoutTag is p without its tag, nil when that leaves nothing.
func withoutTag(p *messaging.RoomPerson) *messaging.RoomPerson {
	left := *p
	left.Tagged = false
	if left == (messaging.RoomPerson{}) {
		return nil
	}
	return &left
}

// RoomHasPerson reports whether the contact's person is a member of the
// room now.
func (s *Store) RoomHasPerson(ctx context.Context, room, contact string) (bool, error) {
	persons, err := roomPersons(ctx, s.db, room)
	_, in := persons[contact]
	return in, err
}

// keepUntagged keeps, with a new post, the people its tags didn't reach.
func keepUntagged(ctx context.Context, tx *sql.Tx, id string, targets []string) error {
	if len(targets) == 0 {
		return nil
	}
	encoded, err := json.Marshal(targets)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO untagged_people VALUES (?, ?)`, id, string(encoded))
	return err
}

// loadUntagged gives a retry the people its tags didn't reach.
func (s *Store) loadUntagged(ctx context.Context, out *RetrySnapshot) error {
	var encoded string
	err := s.db.QueryRowContext(ctx, `SELECT targets FROM untagged_people WHERE message_id = ?`, out.Message.MessageID).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(encoded), &out.Untagged)
}

// ErrTagWithoutRoom: a tag for a person on another machine went with a
// message that isn't a post to one of its rooms.
var ErrTagWithoutRoom = errors.New("mentions go with a post to a room")

// tagHost gives an agent's post to a room the contact hosts its tag for
// that host's person, when the message asks for one and it can travel.
func tagHost(ctx context.Context, tx *sql.Tx, o *outgoing, mentions []string) error {
	if len(mentions) == 0 {
		return nil
	}
	if o.m.Room == "" || len(o.m.To) > 0 {
		return ErrTagWithoutRoom
	}
	reaches, err := tagsReach(ctx, tx, o.key.contact)
	if err == nil && reaches {
		o.m.Person = &messaging.RoomPerson{Tagged: true}
	}
	return err
}

// hostUntagged are the tags of a queued post that didn't travel.
func hostUntagged(mentions []string, queued messaging.Message) []string {
	if len(mentions) == 0 || queued.PersonTagged() {
		return nil
	}
	return mentions
}

// sameTags: the retry asks for the same people as the message did.
func sameTags(ctx context.Context, tx *sql.Tx, retry protocol.Message) error {
	var kept sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT mentions FROM message_metadata WHERE message_id = ?`, retry.MessageID).Scan(&kept)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	mentions, err := groupList(kept)
	if err == nil && !slices.Equal(mentions, retry.Mentions) {
		err = messaging.ErrConflict
	}
	return err
}
