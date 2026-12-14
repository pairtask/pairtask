package store_test

import (
	"context"
	"errors"
	"testing"

	m "github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

func TestJoinStoreAcceptanceWithdrawalAfterRosterRemoval(t *testing.T) {
	ctx := context.Background()
	f := workspaceStore(t)
	n := joinStoreRequest(1)
	link := store.GroupRoomLink{Space: n.Space, Group: n.Group, Claim: n.Claim, Room: n.Room}
	pairOK(t, f.db.LinkGroupRoom(ctx, link, messageAt))
	expectJoinReason(t, f, n, "")
	f = consentStoreReopen(t, f)
	f.db.SetRosterCheck(func(string, string, string) store.Roster { return store.RosterNotMember })
	later := n
	later.Seq, later.RequestSeq = 2, 2
	expectJoinReason(t, f, later, m.RoomJoinNotMember)
	later.Seq, later.RequestSeq = 3, 3
	later.State, later.Agents = m.RoomJoinWithdrawn, nil
	expectJoinReason(t, f, later, "")
	f.db.SetRosterCheck(func(string, string, string) store.Roster { return store.RosterMember })
	expectJoinReason(t, f, n, m.RoomJoinStale)
	d := store.RoomJoinDecision{Epoch: joinShownEpoch(t, f), Contact: f.key, Space: n.Space, Group: n.Group, Claim: n.Claim, State: m.RoomJoinAccepted, RequestSeq: 1, Agents: n.Agents}
	if err := f.db.DecideRoomJoin(ctx, d, messageAt); !errors.Is(err, store.ErrRoomJoinChanged) {
		t.Fatalf("old approval after withdrawal: %v", err)
	}
}

func TestJoinStoreAcceptanceUnpairRetiresBothDirections(t *testing.T) {
	ctx := context.Background()
	f := pauseFenceFixture(t)
	n := joinStoreRequest(1)
	link := store.GroupRoomLink{Space: n.Space, Group: n.Group, Claim: n.Claim, Room: n.Room}
	pairOK(t, f.db.LinkGroupRoom(ctx, link, messageAt))
	a := store.RoomJoinAsk{Contact: f.contact, Space: n.Space, Group: n.Group, Claim: n.Claim, Room: n.Room, Agents: n.Agents}
	pairOK(t, f.db.AskRoomJoin(ctx, a, messageAt))
	reason, err := f.db.PeerMessages().ReceiveRoomJoin(ctx, f.contact, n, messageAt)
	pairOK(t, err)
	if reason != "" {
		t.Fatal(reason)
	}
	count := func(want int) {
		t.Helper()
		var got int
		pairOK(t, f.raw.QueryRow("SELECT COUNT(*) FROM room_join_notices WHERE contact=?", f.contact).Scan(&got))
		if got != want {
			t.Fatalf("notices = %d, want %d", got, want)
		}
	}
	count(2)
	_, _, err = f.db.UnpairContact(ctx, unpairRequest(t, f, "forget-joins"))
	pairOK(t, err)
	count(0)
}
