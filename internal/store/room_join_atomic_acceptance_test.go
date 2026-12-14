package store_test

import (
	"context"
	"testing"

	m "github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

func approvalFixture(t *testing.T) (workspaceStoreFixture, store.RoomJoinDecision) {
	t.Helper()
	f := workspaceStore(t)
	ctx := context.Background()
	f.db.SetRosterCheck(func(string, string, string) store.Roster { return store.RosterMember })
	n := joinStoreRequest(1)
	n.Agents = []string{"alpha", "beta"}
	pairOK(t, f.db.PeerMessages().SetPeerDirectory(ctx, f.key, n.Agents, messageAt))
	pairOK(t, f.db.LinkGroupRoom(ctx, store.GroupRoomLink{Space: n.Space, Group: n.Group, Claim: n.Claim, Room: n.Room, Name: "devs"}, messageAt))
	expectJoinReason(t, f, n, "")
	d := store.RoomJoinDecision{Epoch: joinShownEpoch(t, f), Contact: f.key, Space: n.Space, Group: n.Group, Claim: n.Claim, State: m.RoomJoinAccepted, RequestSeq: 1, Agents: n.Agents}
	return f, d
}

func expectRoomCount(t *testing.T, f workspaceStoreFixture, want int) {
	t.Helper()
	members, err := f.db.RemoteRoomMembers(context.Background(), "team")
	pairOK(t, err)
	if len(members) != want {
		t.Fatalf("expected %d members, got %+v", want, members)
	}
}

func TestJoinStoreAcceptanceAtomicApproval(t *testing.T) {
	f, d := approvalFixture(t)
	ctx := context.Background()
	expectRoomCount(t, f, 0)
	_, err := f.raw.Exec("CREATE TRIGGER stop_notice BEFORE INSERT ON room_join_notices WHEN NEW.side=2 BEGIN SELECT RAISE(ABORT,'test fault'); END")
	pairOK(t, err)
	if err := f.db.DecideRoomJoin(ctx, d, messageAt); err == nil {
		t.Fatal("expected write error")
	}
	expectRoomCount(t, f, 0)
	_, err = f.raw.Exec("DROP TRIGGER stop_notice")
	pairOK(t, err)
	pairOK(t, f.db.DecideRoomJoin(ctx, d, messageAt))
	expectRoomCount(t, f, 2)
	d.State, d.Agents = m.RoomJoinDeclined, nil
	if err := f.db.DecideRoomJoin(ctx, d, messageAt); err == nil {
		t.Fatal("overwrote acceptance")
	}
	expectRoomCount(t, f, 2)
}

func TestJoinStoreAcceptanceNoPartialGrant(t *testing.T) {
	ctx := context.Background()
	f, d := approvalFixture(t)
	pairOK(t, f.db.PeerMessages().SetPeerDirectory(ctx, f.key, []string{"alpha"}, messageAt))
	if err := f.db.DecideRoomJoin(ctx, d, messageAt); err == nil {
		t.Fatal("approved after beta unshared")
	}
	expectRoomCount(t, f, 0)
	pairOK(t, f.db.JoinRemoteRoom(ctx, store.RemoteRoomMember{Room: "team", Contact: f.key, Agent: "alpha"}))
	d.Agents = []string{"alpha"}
	pairOK(t, f.db.DecideRoomJoin(ctx, d, messageAt))
	expectRoomCount(t, f, 1)
	pairOK(t, f.db.UnlinkGroupRoom(ctx, d.Space, d.Group))
	expectRoomCount(t, f, 1)
}

func joinShownEpoch(t *testing.T, f workspaceStoreFixture) int64 {
	t.Helper()
	held, err := f.db.RoomJoinsHeld(context.Background())
	pairOK(t, err)
	if len(held) != 1 || held[0].Epoch < 1 {
		t.Fatalf("held %+v", held)
	}
	return held[0].Epoch
}

func TestJoinStoreAcceptanceStaleApproval(t *testing.T) {
	f, d := approvalFixture(t)
	ctx := context.Background()
	stale := d
	stale.Epoch++
	if err := f.db.DecideRoomJoin(ctx, stale, messageAt); err == nil {
		t.Fatal("approved under another pairing")
	}
	expectRoomCount(t, f, 0)
	pairOK(t, f.db.UnlinkGroupRoom(ctx, d.Space, d.Group))
	if err := f.db.DecideRoomJoin(ctx, d, messageAt); err == nil {
		t.Fatal("approved after unlink")
	}
	expectRoomCount(t, f, 0)
}
