package store_test

import (
	"context"
	"errors"
	"testing"

	m "github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

func TestJoinStoreAcceptanceRetryAcrossRestart(t *testing.T) {
	ctx := context.Background()
	f := workspaceStore(t)
	n := joinStoreRequest(1)
	a := store.RoomJoinAsk{Contact: f.key, Space: n.Space, Group: n.Group, Claim: n.Claim, Room: n.Room, Agents: n.Agents}
	pairOK(t, f.db.AskRoomJoin(ctx, a, messageAt))
	pairOK(t, f.db.WithdrawRoomJoin(ctx, a, messageAt))
	f = consentStoreReopen(t, f)
	p := f.db.PeerMessages()
	reply := m.RoomJoinReply{Side: n.Side, Space: n.Space, Group: n.Group, Claim: n.Claim, Seq: 1, RequestSeq: 1, Reason: m.RoomJoinFull}
	pairOK(t, p.SettleRoomJoin(ctx, f.key, reply))
	q, err := p.PendingRoomJoins(ctx, f.key, 16)
	pairOK(t, err)
	if len(q) != 1 || q[0].State != m.RoomJoinWithdrawn {
		t.Fatalf("expected one withdrawal: %+v", q)
	}
	if q[0].Seq != 2 || len(q[0].Agents) != 0 {
		t.Fatalf("queued after stale reply %+v", q)
	}
	reply.Seq, reply.RequestSeq, reply.Reason = 2, 2, ""
	pairOK(t, p.SettleRoomJoin(ctx, f.key, reply))
	f = consentStoreReopen(t, f)
	q, err = f.db.PeerMessages().PendingRoomJoins(ctx, f.key, 16)
	pairOK(t, err)
	if len(q) != 0 {
		t.Fatalf("settled notice requeued %+v", q)
	}
}

func TestJoinStoreAcceptanceLegacyHost(t *testing.T) {
	ctx := context.Background()
	f := workspaceStore(t)
	n := joinStoreRequest(1)
	a := store.RoomJoinAsk{Contact: f.key, Space: n.Space, Group: n.Group, Claim: n.Claim, Room: n.Room, Agents: n.Agents}
	_, err := f.raw.Exec("UPDATE peer_contacts SET peer_version=? WHERE identity_key=?", m.RoomVersion, f.key)
	pairOK(t, err)
	if err = f.db.AskRoomJoin(ctx, a, messageAt); !errors.Is(err, store.ErrRoomJoinsUnsupported) {
		t.Fatalf("legacy host: %v", err)
	}
	views, err := f.db.RoomJoinsAsked(ctx)
	pairOK(t, err)
	if len(views) != 0 {
		t.Fatalf("queued for old host %+v", views)
	}
}
