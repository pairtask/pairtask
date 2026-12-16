package messaging_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	m "github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/store"
)

// Keep the real pairing, directory and message phases. Only the join
// store is scripted so a version 15 peer can be exercised on either end.
type joinRecorder struct {
	*store.PeerMessages
	enabled           bool
	pending, received []m.RoomJoin
	replies           []m.RoomJoinReply
	reason            string
}

func (r *joinRecorder) KeepsRoomJoins() bool { return r.enabled }
func (r *joinRecorder) PendingRoomJoins(_ context.Context, _ string, max int) ([]m.RoomJoin, error) {
	return r.pending[:min(max, len(r.pending))], nil
}
func (r *joinRecorder) SettleRoomJoin(_ context.Context, _ string, v m.RoomJoinReply) error {
	r.replies = append(r.replies, v)
	return nil
}
func (r *joinRecorder) ReceiveRoomJoin(_ context.Context, _ string, v m.RoomJoin, _ time.Time) (string, error) {
	r.received = append(r.received, v)
	return r.reason, nil
}
func joinSide(t *testing.T, peer string) (presenceSide, *joinRecorder) {
	t.Helper()
	side := newPresenceSide(t, peer, false, m.Presence{Kind: m.KindDesktop})
	r := &joinRecorder{PeerMessages: side.store.(*store.PeerMessages), enabled: true}
	side.store = r
	return side, r
}
func memberNotice() m.RoomJoin {
	return m.RoomJoin{Side: 1, Space: joinSpace, Group: joinGroup, Claim: joinClaim, Room: "ops", State: "asked", Seq: 7, RequestSeq: 7, At: sessionAt.UTC(), Agents: []string{"agent-a"}}
}

func TestGroupRoomJoinPhaseBothDirections(t *testing.T) {
	dial, a := joinSide(t, sessionContact)
	serve, b := joinSide(t, presencePeer)
	asked := memberNotice()
	earlier := asked
	earlier.Side, earlier.State, earlier.Seq, earlier.RequestSeq = 2, "accepted", 11, 5
	a.pending = []m.RoomJoin{asked}
	a.reason = "unknown_request"
	b.pending = []m.RoomJoin{earlier}
	v, result := exchangeResult(t, dial, serve)
	if v != m.RoomMemberVersion {
		t.Fatalf("negotiated %d", v)
	}
	if result.RoomJoinsSent != 1 || result.RoomJoinsStored != 1 {
		t.Fatalf("unexpected counters %+v", result)
	}
	if !reflect.DeepEqual(a.received, b.pending) || !reflect.DeepEqual(b.received, a.pending) {
		t.Fatal("notices changed in transit")
	}
	want := m.RoomJoinReply{Side: 1, Space: joinSpace, Group: joinGroup, Claim: joinClaim, Seq: 7, RequestSeq: 7}
	if !reflect.DeepEqual(a.replies, []m.RoomJoinReply{want}) {
		t.Fatalf("member replies %+v", a.replies)
	}
	want.Side, want.Seq, want.RequestSeq, want.Reason = 2, 11, 5, "unknown_request"
	if !reflect.DeepEqual(b.replies, []m.RoomJoinReply{want}) {
		t.Fatalf("host replies %+v", b.replies)
	}
}

func TestGroupRoomJoinPhaseAbsentForRoomOnlyPeer(t *testing.T) {
	for _, legacyDialer := range []bool{true, false} {
		dial, a := joinSide(t, sessionContact)
		serve, b := joinSide(t, presencePeer)
		a.enabled, b.enabled = !legacyDialer, legacyDialer
		a.pending, b.pending = []m.RoomJoin{memberNotice()}, []m.RoomJoin{memberNotice()}
		if v := exchange(t, dial, serve); v != 15 {
			t.Fatalf("negotiated %d, want 15", v)
		}
		if len(a.received)+len(b.received)+len(a.replies)+len(b.replies) != 0 {
			t.Fatal("room-only round carried join traffic")
		}
	}
}
