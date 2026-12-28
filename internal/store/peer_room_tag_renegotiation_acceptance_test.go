package store_test

import (
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

func TestPeerRoomTagSurvivesDowngradeBeforeDelivery(t *testing.T) {
	ctx := t.Context()
	f := newRoomCopyFixture(t, 1)
	key := f.contacts[0]
	_, err := f.raw.Exec("UPDATE peer_contacts SET peer_version=? WHERE identity_key=?", int(messaging.RoomTagVersion), key)
	pairOK(t, err)
	pairOK(t, f.db.AddRoomPerson(ctx, copyRoom, key))

	post := protocol.Message{Type: protocol.TypeMsg, Seq: 1, TS: &messageAt, Room: copyRoom,
		From: "sender", To: protocol.Broadcast, Origin: protocol.OriginAgent, Payload: []byte(`{"text":"please look"}`),
		MessageID: "tag-pending-reconnect", Durable: true, AckRequested: true, Mentions: []string{"operator@" + key}}
	admitted, err := f.db.PersistPublicPost(ctx, store.PublicPost{Msg: post, People: map[string]string{key: post.Mentions[0]}})
	pairOK(t, err)
	pairEqual(t, len(admitted.Untagged), 0)

	// The store treats seals as opaque. Distinguish the two envelopes so the
	// compatibility path must replace the seal when it removes the tag.
	sealer := func(_ string, message messaging.Message) []byte {
		if message.PersonTagged() {
			return []byte("tagged copy")
		}
		return []byte("ordinary copy")
	}
	_, err = f.db.DrainRoomCopies(ctx, sealer, messageAt)
	pairOK(t, err)
	broker := f.db.PeerMessages().WithSealer(sealer)
	offer := func(version byte) messaging.Row {
		t.Helper()
		limit := messaging.SessionLimit
		limit.Version = version
		rows, err := broker.Offer(ctx, key, messageAt, limit)
		pairOK(t, err)
		pairEqual(t, len(rows), 1)
		return rows[0]
	}
	newer := offer(messaging.RoomTagVersion)
	pairEqual(t, newer.PersonTagged(), true)
	pairEqual(t, newer.PersonCopy(), true)
	pairEqual(t, string(newer.Seal), "tagged copy")

	older := offer(messaging.ReviewBindVersion)
	pairEqual(t, older.ID, newer.ID)
	pairEqual(t, older.Text, newer.Text)
	pairEqual(t, older.PersonCopy(), true)
	pairEqual(t, older.Person.Gen, newer.Person.Gen)
	pairEqual(t, older.PersonTagged(), false)
	pairEqual(t, string(older.Seal), "ordinary copy")
}
