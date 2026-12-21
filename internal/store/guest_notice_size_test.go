package store_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

// Valid room memberships can exceed the listing page. The notice must still reach the guest.
func TestGuestNoticeNearTextLimit(t *testing.T) {
	f := newRoomCopyFixture(t, 3)
	author := f.contacts[0]
	for j, key := range f.contacts[1:] {
		setWorkspaceAlias(t, f.db, key, []string{"SiteA", "SiteB"}[j])
		agents := make([]string, messaging.MaxAgents)
		for i := range agents {
			agents[i] = fmt.Sprintf("a%02d%s", i, strings.Repeat("x", 114+i%2))
		}
		pairOK(t, f.db.PeerMessages().SetPeerDirectory(t.Context(), key, agents, messageAt))
		for _, id := range agents {
			pairOK(t, f.db.JoinRemoteRoom(t.Context(), store.RemoteRoomMember{Room: copyRoom, Contact: key, Agent: id}))
		}
		_, err := f.raw.Exec("UPDATE peer_contacts SET peer_version=? WHERE identity_key=?", messaging.CopySealVersion-1, key)
		pairOK(t, err)
	}
	m := messageWire("from-guest", 1)
	m.From, m.To, m.Room = "worker", nil, copyRoom
	_, err := f.db.PeerMessages().Accept(t.Context(), author, m, messageAt)
	pairOK(t, err)
	imp := pendingGuestCopy(t, f.db)
	got, err := f.db.ImportRemote(t.Context(), imp, 1, messageAt)
	pairOK(t, err)
	pairEqual(t, got.State, store.ImportImported)
	pairEqual(t, len(got.Excluded), 2*messaging.MaxAgents)
	var notice string
	pairOK(t, f.raw.QueryRow("SELECT text FROM room_copies_pending WHERE contact=? AND message_id LIKE 'missed-%'", author).Scan(&notice))
	d := f.drain(t)
	n := f.count(t, "SELECT COUNT(*) FROM peer_messages WHERE contact=? AND direction='out' AND message_id LIKE 'missed-%'", author)
	t.Logf("excluded=%d, notice bytes=%d, allowed=%d, queued=%d, dropped=%d", len(got.Excluded), len(notice), messaging.TextBytes, n, len(d.Dropped))
	if len(d.Dropped) > 0 {
		t.Logf("drop reason: %v", d.Dropped[0].Reason)
	}
	if !messaging.ValidText(notice) || n != 1 {
		t.Error("guest did not get a valid queued notice")
	}
}
