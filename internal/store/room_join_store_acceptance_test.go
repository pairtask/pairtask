package store_test

import (
	"context"
	"fmt"
	"testing"

	m "github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

func joinStoreRequest(i int) m.RoomJoin {
	return m.RoomJoin{Side: m.RoomJoinMember, Space: "0123456789abcdef0123456789abcdef", Group: fmt.Sprintf("%032x", i), Claim: fmt.Sprintf("%032x", 100+i), Room: "team", State: m.RoomJoinAsked, Seq: 1, RequestSeq: 1, Agents: []string{"sender"}, At: messageAt}
}

func expectJoinReason(t *testing.T, f workspaceStoreFixture, n m.RoomJoin, want string) {
	t.Helper()
	got, err := f.db.PeerMessages().ReceiveRoomJoin(context.Background(), f.key, n, messageAt)
	pairOK(t, err)
	if got != want {
		t.Fatalf("%s seq %d got %q want %q", n.Group, n.Seq, got, want)
	}
}

func TestLegacyGroupAskIsSettledWithoutAdmission(t *testing.T) {
	f := workspaceStore(t)
	ctx := context.Background()
	n := joinStoreRequest(1)
	f.db.SetRosterCheck(func(string, string, string) store.Roster { return store.RosterMember })
	pairOK(t, f.db.LinkGroupRoom(ctx, store.GroupRoomLink{Space: n.Space, Group: n.Group, Claim: n.Claim, Room: n.Room, Name: "devs"}, messageAt))
	pairOK(t, f.db.PeerMessages().SetPeerDirectory(ctx, f.key, n.Agents, messageAt))
	expectJoinReason(t, f, n, m.RoomJoinNotHost)
	f = consentStoreReopen(t, f)
	expectJoinReason(t, f, n, m.RoomJoinNotHost)
	members, err := f.db.RemoteRoomMembers(ctx, n.Room)
	pairOK(t, err)
	pairEqual(t, len(members), 0)
}
