package store_test

import (
	"encoding/base64"
	"strings"
	"testing"

	m "github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// At the store boundary seals are opaque. Keep the two distinct so a
// swapped or stripped seal fails before testing a session downgrade.
func stageOperatorCopy(t *testing.T, f *roomCopyFixture) []string {
	t.Helper()
	post := protocol.Message{Type: protocol.TypeMsg, Seq: 1, TS: &messageAt, From: protocol.OperatorID, To: protocol.Broadcast, Room: copyRoom,
		MessageID: "operator-copy", Origin: protocol.OriginOperator, Payload: []byte(`{"text":"room post"}`), Durable: true, AckRequested: true, Seal: base64.StdEncoding.EncodeToString([]byte("original"))}
	a, err := f.db.PersistPublicBroadcast(t.Context(), post, nil)
	pairOK(t, err)
	_, err = f.db.DrainRoomCopies(t.Context(), func(string, m.Message) []byte { return []byte("relay") }, messageAt)
	pairOK(t, err)
	return a.Excluded
}

func TestCopyKnownOlderPeerIsMissedAtStaging(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	key := f.contacts[0]
	_, err := f.raw.Exec("UPDATE peer_contacts SET peer_version=? WHERE identity_key=?", int(m.OfferVersion), key)
	pairOK(t, err)
	pairEqual(t, len(stageOperatorCopy(t, f)), 1)
	pairEqual(t, f.staged(t, key), 0)
	pairEqual(t, f.queued(t, key), 0)
}

func TestCopySessionDowngradeNeverStripsOrigin(t *testing.T) {
	f := newRoomCopyFixture(t, 1)
	key := f.contacts[0]
	pairEqual(t, len(stageOperatorCopy(t, f)), 0)
	p := f.db.PeerMessages()
	offer := func(version byte) []m.Row {
		t.Helper()
		limit := m.SessionLimit
		limit.Version = version
		rows, err := p.Offer(t.Context(), key, messageAt, limit)
		pairOK(t, err)
		return rows
	}
	rows := offer(m.CopySealVersion)
	pairEqual(t, len(rows), 1)
	pairEqual(t, string(rows[0].Origin), "original")
	pairEqual(t, string(rows[0].Seal), "relay")
	pairEqual(t, len(offer(m.OfferVersion)), 0)
	pairEqual(t, len(offer(m.CopySealVersion)), 0)
	kept := messagePage(t, p, key)
	pairEqual(t, len(kept), 1)
	pairEqual(t, kept[0].State, m.StateRefused)
	pairEqual(t, kept[0].Refusal.Class, m.Terminal)
	pairEqual(t, kept[0].Refusal.Reason, "peer_too_old")
}

// #723: the guest's notice names why each member missed the post, so a
// workspace too old for signed room posts isn't mistaken for a full inbox.
func TestGuestMissedNoticeNamesEachCause(t *testing.T) {
	text := store.MissedText("dev", []string{"reviewer"}, []string{"tester@studio"}, []string{"claude-code@home"})
	for _, want := range []string{
		"Your post to #dev was accepted, but it won't reach everyone.",
		"reviewer: their inbox here is full.",
		"tester@studio: too many copies are waiting for their workspace.",
		"claude-code@home: their workspace's pairtask is too old to receive signed room posts.",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("notice %q lacks %q", text, want)
		}
	}
	only := store.MissedText("dev", nil, nil, []string{"claude-code@home"})
	for _, absent := range []string{"inbox", "too many copies"} {
		if strings.Contains(only, absent) {
			t.Fatalf("a version-only miss mentions %q: %q", absent, only)
		}
	}
}
