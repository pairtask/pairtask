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

func TestJoinStoreAcceptanceOutcomeScope(t *testing.T) {
	ctx := context.Background()
	f := workspaceStore(t)
	n := joinStoreRequest(1)
	a := store.RoomJoinAsk{Contact: f.key, Space: n.Space, Group: n.Group, Claim: n.Claim, Room: n.Room, Agents: n.Agents}
	pairOK(t, f.db.AskRoomJoin(ctx, a, messageAt))
	f = consentStoreReopen(t, f)
	n.Side, n.State = m.RoomJoinHost, m.RoomJoinAccepted
	bad := n
	bad.Room = "elsewhere"
	expectJoinReason(t, f, bad, m.RoomJoinUnknownRequest)
	bad = n
	bad.Agents = []string{"other"}
	expectJoinReason(t, f, bad, m.RoomJoinUnknownRequest)
	expectJoinReason(t, f, n, "")
	expectJoinReason(t, f, n, "")
	pairOK(t, f.db.AskRoomJoin(ctx, a, messageAt))
	expectJoinReason(t, f, n, m.RoomJoinUnknownRequest)
	views, err := f.db.RoomJoinsAsked(ctx)
	pairOK(t, err)
	if len(views) != 1 {
		t.Fatalf("expected one request: %+v", views)
	}
	if views[0].Outcome.State != "" || views[0].Request.Seq != 2 {
		t.Fatalf("new request %+v", views)
	}
}

func TestJoinStoreAcceptancePendingBound(t *testing.T) {
	ctx := context.Background()
	f := workspaceStore(t)
	for i := 1; i <= 17; i++ {
		n := joinStoreRequest(i)
		l := store.GroupRoomLink{Space: n.Space, Group: n.Group, Claim: n.Claim, Room: n.Room}
		pairOK(t, f.db.LinkGroupRoom(ctx, l, messageAt))
		if i == 1 {
			n.State = m.RoomJoinWithdrawn
			n.Agents = nil
		}
		expectJoinReason(t, f, n, "")
	}
	n := joinStoreRequest(1)
	n.Seq, n.RequestSeq = 2, 2
	expectJoinReason(t, f, n, m.RoomJoinFull)
	n = joinStoreRequest(2)
	expectJoinReason(t, f, n, "")
	n.Seq, n.RequestSeq = 2, 2
	expectJoinReason(t, f, n, "")
}
