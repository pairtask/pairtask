package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// roomCopyFixture is a store with a room whose remote members are "worker"
// on each contact made, and a local agent "sender" shared with them.
type roomCopyFixture struct {
	db       *store.Store
	raw      *sql.DB
	contacts []string
	seq      uint64
}

const copyRoom = "engineering"

func newRoomCopyFixture(t *testing.T, contacts int) *roomCopyFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "copies.db")
	f := &roomCopyFixture{db: pairSQLite(t, path)}
	raw, err := sql.Open("sqlite", path)
	pairOK(t, err)
	t.Cleanup(func() { _ = raw.Close() })
	f.raw = raw
	routingRegister(t, f.db, "sender", "filler")
	_, err = f.db.CreateRoom(context.Background(), copyRoom)
	pairOK(t, err)
	for n := 1; n <= contacts; n++ {
		key := messageContact(t, f.db, n)
		pairOK(t, f.db.PeerMessages().SetPeerDirectory(context.Background(), key, []string{"worker"}, messageAt))
		_, err := f.db.PeerMessages().Share(context.Background(), key, []string{"sender", "filler"}, messageAt)
		pairOK(t, err)
		_, err = raw.Exec(`INSERT INTO room_remote_members (room_id, contact, agent_id, pairing_epoch, joined_at)
SELECT ?, identity_key, 'worker', pairing_epoch, '2026-01-01T00:00:00Z' FROM peer_contacts WHERE identity_key = ?`, copyRoom, key)
		pairOK(t, err)
		f.contacts = append(f.contacts, key)
	}
	return f
}

// post persists the sender's room post and drains; it returns the members
// the post missed.
func (f *roomCopyFixture) post(t *testing.T, id string) []string {
	t.Helper()
	return f.postAs(t, "sender", id)
}

// postAs is post by another local agent.
func (f *roomCopyFixture) postAs(t *testing.T, from, id string) []string {
	t.Helper()
	f.seq++
	msg := protocol.Message{Type: protocol.TypeMsg, Seq: f.seq, TS: &messageAt, From: from, To: protocol.Broadcast, Room: copyRoom,
		MessageID: id, Origin: protocol.OriginAgent, Payload: []byte(`{"text":"room post"}`), Durable: true, AckRequested: true}
	audience, err := f.db.PersistPublicBroadcast(context.Background(), msg, nil)
	pairOK(t, err)
	f.drain(t)
	return audience.Excluded
}

func (f *roomCopyFixture) drain(t *testing.T) store.RoomCopyDrain {
	t.Helper()
	d, err := f.db.DrainRoomCopies(context.Background(), nil, messageAt)
	pairOK(t, err)
	return d
}

func (f *roomCopyFixture) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	pairOK(t, f.raw.QueryRow(q, args...).Scan(&n))
	return n
}

func (f *roomCopyFixture) staged(t *testing.T, contact string) int {
	return f.count(t, `SELECT COUNT(*) FROM room_copies_pending WHERE contact = ?`, contact)
}

func (f *roomCopyFixture) queued(t *testing.T, contact string) int {
	return f.count(t, `SELECT COUNT(*) FROM peer_messages WHERE contact = ? AND direction = 'out'`, contact)
}

// deliver marks a contact's queued copies delivered, as a healthy link does.
func (f *roomCopyFixture) deliver(t *testing.T, contact string) {
	t.Helper()
	_, err := f.raw.Exec(`UPDATE peer_messages SET state = 'delivered' WHERE contact = ? AND direction = 'out' AND state = 'queued'`, contact)
	pairOK(t, err)
}

func (f *roomCopyFixture) pause(t *testing.T, contact string) {
	t.Helper()
	_, err := f.raw.Exec(`UPDATE peer_contacts SET paused_at = '2026-01-01T00:00:00Z' WHERE identity_key = ?`, contact)
	pairOK(t, err)
}

// #622: a stalled workspace fills its outbox, then its staged bound; later
// posts name its member as missed, and a healthy workspace gets every copy
// throughout.
func TestRoomCopiesStalledWorkspaceIsBoundedAndHealthyOneFlows(t *testing.T) {
	f := newRoomCopyFixture(t, 2)
	stalled, healthy := f.contacts[0], f.contacts[1]
	f.pause(t, stalled)
	const outbox, bound, extra = 64, 256, 3
	var missed []string
	for i := range outbox + bound + extra {
		missed = append(missed, f.post(t, fmt.Sprintf("post-%03d", i))...)
		f.deliver(t, healthy)
	}
	pairEqual(t, f.queued(t, healthy), outbox+bound+extra)
	pairEqual(t, f.staged(t, healthy), 0)
	pairEqual(t, f.queued(t, stalled), outbox)
	pairEqual(t, f.staged(t, stalled), bound)
	pairEqual(t, len(missed), extra)
	for _, m := range missed {
		if !strings.HasPrefix(m, "worker@") {
			t.Fatalf("missed member %q", m)
		}
	}
}

// #622: a drain takes a bounded batch from each workspace in turn.
func TestRoomCopiesDrainInBoundedFairBatches(t *testing.T) {
	f := newRoomCopyFixture(t, 2)
	a, b := f.contacts[0], f.contacts[1]
	f.pause(t, a)
	f.pause(t, b)
	for i := range 64 + 40 {
		f.post(t, fmt.Sprintf("post-%03d", i))
	}
	pairEqual(t, f.staged(t, a), 40)
	pairEqual(t, f.staged(t, b), 40)
	f.deliver(t, a)
	f.deliver(t, b)
	d := f.drain(t)
	if !slices.Contains(d.Queued, a) || !slices.Contains(d.Queued, b) {
		t.Fatalf("a drain served %v", d.Queued)
	}
	pairEqual(t, f.staged(t, a), 40-32)
	pairEqual(t, f.staged(t, b), 40-32)
}

// #622: grants changing while copies wait: a post by an agent not shared
// there is never staged, so a later share releases nothing; a share
// revoked before the drain drops the staged copy.
func TestRoomCopiesFollowGrantsDuringBacklog(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	contact := f.contacts[0]
	f.pause(t, contact)
	for i := range 64 {
		f.postAs(t, "filler", fmt.Sprintf("fill-%02d", i))
	}
	_, err := f.db.PeerMessages().Unshare(context.Background(), contact, []string{"sender"}, messageAt)
	pairOK(t, err)
	f.post(t, "before-consent")
	pairEqual(t, f.staged(t, contact), 0)
	_, err = f.db.PeerMessages().Share(context.Background(), contact, []string{"sender"}, messageAt)
	pairOK(t, err)
	f.post(t, "after-consent")
	pairEqual(t, f.staged(t, contact), 1)
	_, err = f.db.PeerMessages().Unshare(context.Background(), contact, []string{"sender"}, messageAt)
	pairOK(t, err)
	f.deliver(t, contact)
	d := f.drain(t)
	pairEqual(t, len(d.Dropped), 1)
	pairEqual(t, f.staged(t, contact), 0)
	pairEqual(t, f.count(t, `SELECT COUNT(*) FROM peer_messages WHERE message_id IN ('before-consent', 'after-consent')`), 0)
}

// #622: a guest's missed-members notice past a full return link waits
// staged, leaves once the link has room, and leaves once.
func TestRoomCopiesGuestNoticeSurvivesFullReturnLink(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	contact := f.contacts[0]
	f.pause(t, contact)
	for i := range 64 {
		f.postAs(t, "filler", fmt.Sprintf("fill-%02d", i))
	}
	pairOK(t, store.TellGuestMissed(f.db, store.GuestNotice{Contact: contact, Sender: "worker", RemoteID: strings.Repeat("g", 128), Room: copyRoom,
		Excluded: []string{"stalled"}}))
	f.drain(t)
	pairEqual(t, f.staged(t, contact), 1)
	notices := func() int {
		return f.count(t, `SELECT COUNT(*) FROM peer_messages WHERE contact = ? AND message_id LIKE 'missed-%'`, contact)
	}
	pairEqual(t, notices(), 0)
	f.deliver(t, contact)
	f.drain(t)
	f.drain(t)
	pairEqual(t, f.staged(t, contact), 0)
	pairEqual(t, notices(), 1)
}
