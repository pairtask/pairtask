package hub

import (
	"context"
	"crypto"

	"fmt"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"

	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/internal/store"
)

type groupPipe struct {
	in, out chan []byte
	done    <-chan struct{}
}

func groupPipes(done <-chan struct{}) (messaging.Frames, messaging.Frames) {
	a, b := make(chan []byte, 64), make(chan []byte, 64)
	return groupPipe{in: a, out: b, done: done}, groupPipe{in: b, out: a, done: done}
}

func (p groupPipe) Send(b []byte) error {
	select {
	case p.out <- append([]byte{}, b...):
		return nil
	case <-p.done:
		return io.EOF
	}
}

func (p groupPipe) Recv() ([]byte, error) {
	select {
	case b := <-p.in:
		return b, nil
	case <-p.done:
		return nil, io.EOF
	}
}

func groupContact(t *testing.T, h *Hub, key string) {
	t.Helper()
	ctx := context.Background()
	at := time.Now()
	op := "join-group"
	_, err := h.store.BeginJoin(ctx, peer.JoinStart{OperationID: op, Joiner: h.identity.Fingerprint(), Name: "Local", Destination: "peer:443", At: at})
	messageWorkerOK(t, err)
	_, err = h.store.SetCorrelation(ctx, op, peer.InviterHello{InvitationID: "inv-" + op, OperationID: "remote-" + op}, at)
	messageWorkerOK(t, err)
	row, err := h.store.RecordVerified(ctx, op, peer.ExchangeResult{Peer: key, TranscriptID: make([]byte, 64)}, at)
	messageWorkerOK(t, err)
	_, err = h.store.RecordReceipt(ctx, op, peer.JoinReceipt{InvitationID: row.InvitationID, InviterOperationID: row.InviterOperationID, Joiner: row.Joiner, TranscriptID: row.TranscriptID}, at)
	messageWorkerOK(t, err)
	_, err = h.store.RecordDecision(ctx, op, peer.PairingAccepted, at)
	messageWorkerOK(t, err)
	_, err = h.store.RecordDecisionConfirmed(ctx, op, peer.PairingAccepted, at)
	messageWorkerOK(t, err)

}

func groupRound(t *testing.T, h, m *Hub) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	a, b := groupPipes(ctx.Done())
	done := make(chan error, 1)
	go func() {
		_, err := (messaging.Session{Now: time.Now, Frames: b, Store: h.store.PeerMessages(), Contact: m.identity.Fingerprint()}).Serve(ctx)
		done <- err
	}()
	res, err := (messaging.Session{Now: time.Now, Frames: a, Store: m.store.PeerMessages(), Contact: h.identity.Fingerprint()}).Dial(ctx)
	messageWorkerOK(t, err)
	messageWorkerOK(t, <-done)

	if res.RefusalsRecorded != 0 {
		t.Fatal("receiver refused a room copy")
	}
}

// Two independent stores exchange directory, notices and room posts through
// the real messaging session. Only the transport and directory are fixtures.
func TestGroupRoomTwoOperators(t *testing.T) {
	ctx := context.Background()
	b := newRetryFixture(t).h
	f, dir, _, contact := pairedGroupFixture(t, b.identity)
	h, link := f.h, dir.link
	room := *link.Room
	now := time.Now()
	var err error
	b.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) { return dir, nil }})
	messageWorkerOK(t, b.store.PinSpace(ctx, f.pin))
	messageWorkerOK(t, b.KeepSpaceMap(ctx, hubSpaceID, dir.current))
	groupContact(t, h, contact)
	groupContact(t, b, room.Host)
	messageWorkerOK(t, h.store.LinkGroupRoom(ctx, store.GroupRoomLink{Space: hubSpaceID, Group: link.ID, Claim: room.Claim, Room: room.Name, Name: link.Name}, now))
	messageWorkerOK(t, h.loadHostedGroups(ctx))
	agents := []string{"alpha", "beta"}
	for _, agent := range agents {
		_, err = b.store.ClaimPendingFor(ctx, protocol.Recipient{AgentID: agent, SessionID: "session-" + agent}, 12)
		messageWorkerOK(t, err)
	}
	_, err = b.store.PeerMessages().Share(ctx, room.Host, agents, now)
	messageWorkerOK(t, err)
	ask := protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupAsk, Space: hubSpaceID, Group: link.ID, Agents: agents}
	ask.Contact, ask.Claim, ask.Room = room.Host, room.Claim, room.Name
	stale := ask
	stale.Claim = link.ID
	if err := runMapOp(t, b, stale, nil); err == nil {
		t.Fatal("asked on a replaced claim")
	}
	messageWorkerOK(t, runMapOp(t, b, ask, nil))
	groupRound(t, h, b)

	expectGroupMembers(t, h, room.Name)
	groupPost(t, h, room.Name, 1)
	approveBeta(t, f, b, link)
	expectGroupMembers(t, h, room.Name, "beta")
	groupPost(t, h, room.Name, 2)
	groupDrain(t, h, 1)
	groupRound(t, h, b)
	expectBetaPost(t, b, room.Host)
	_, err = b.store.PeerMessages().Unshare(ctx, room.Host, []string{"beta"}, time.Now())
	messageWorkerOK(t, err)
	groupRound(t, h, b)
	listed, e := h.store.PeerMessages().PeerDirectory(ctx, contact)
	messageWorkerOK(t, e)
	if !slices.Equal(listed, []string{"alpha"}) {
		t.Fatalf("directory %+v", listed)
	}
	groupPost(t, h, room.Name, 3)
	groupDrain(t, h, 0)
}

func expectGroupMembers(t *testing.T, h *Hub, room string, want ...string) {
	t.Helper()
	members, e := h.store.RemoteRoomMembers(context.Background(), room)
	messageWorkerOK(t, e)
	var got []string
	for _, member := range members {
		got = append(got, member.Agent)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
}

func groupPost(t *testing.T, h *Hub, room string, seq uint64) {
	ctx := context.Background()
	t.Helper()
	at := time.Now().UTC()
	id := fmt.Sprintf("post-%d", seq)
	audit, e := h.store.RecordOperatorAudit(ctx, store.OperatorAudit{Action: "send", MessageID: id, Result: store.AuditPending})
	messageWorkerOK(t, e)
	msg := protocol.Message{Type: protocol.TypeMsg, MessageID: id, Seq: seq, TS: &at, Origin: protocol.OriginOperator, From: "operator", To: "*", Room: room, Payload: []byte(fmt.Sprintf(`{"text":"post-%d"}`, seq))}
	messageWorkerOK(t, h.store.PersistOperatorMessage(ctx, store.OperatorMessage{Msg: msg, Scope: store.OperatorScope{Kind: store.ScopeAll}, AuditID: audit}))
}

func approveBeta(t *testing.T, f retryFixture, b *Hub, link space.GroupLink) {
	t.Helper()
	ctx, h := context.Background(), f.h
	result, e := h.groupRoomsResult(ctx, ctx, f.pin)
	messageWorkerOK(t, e)
	if len(result.GroupRooms) != 1 || len(result.GroupRooms[0].Requests) != 1 {
		t.Fatalf("requests %+v", result.GroupRooms)
	}
	q := result.GroupRooms[0].Requests[0]
	approve := protocol.SpaceRequest{Op: protocol.SpaceOpMapGroupDecide, Space: hubSpaceID, Group: link.ID, Contact: q.Contact, Claim: q.Claim, Pairing: q.Pairing, RequestSeq: q.RequestSeq, Decision: protocol.GroupDecisionAccept, Agents: []string{"beta"}}
	messageWorkerOK(t, runMapOp(t, h, approve, nil))

	groupRound(t, h, b)
	result, e = b.groupRoomsResult(ctx, ctx, f.pin)
	messageWorkerOK(t, e)
	got := result.GroupRooms[0].Ask
	if got == nil || got.Outcome != "accepted" {
		t.Fatalf("outcome %+v", got)
	}
	if !slices.Equal(got.Added, []string{"beta"}) {
		t.Fatalf("outcome %+v", got)
	}

}

func groupDrain(t *testing.T, h *Hub, want int) {
	ctx := context.Background()
	t.Helper()
	out, e := h.store.DrainRoomCopies(ctx, nil, time.Now())
	messageWorkerOK(t, e)
	if len(out.Queued) != want || len(out.Dropped) != 0 {
		t.Fatalf("drain %+v", out)
	}
}

func expectBetaPost(t *testing.T, b *Hub, host string) {
	t.Helper()
	rows, _, e := b.store.PeerMessages().Page(context.Background(), host, 0, 10)
	messageWorkerOK(t, e)
	if len(rows) != 1 || rows[0].Message.ID != "post-2" {
		t.Fatalf("post history changed: %+v", rows)
	}
	if !slices.Equal(rows[0].Message.To, []string{"beta"}) {
		t.Fatalf("post audience or history changed: %+v", rows)
	}
}
