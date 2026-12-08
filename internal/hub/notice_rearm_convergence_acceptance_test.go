package hub

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/internal/store"
)

// #529 end to end (fixture by codex-1): an unpair notice that ran out while
// the peer was away keeps the peer on the old pairing, which refuses a new
// one; the roster shows the peer online, the notice is re-armed and sent
// in a real control session between both stores, and the two then install
// one fresh pairing.
func TestNoticeRearmAcceptanceRosterReturnRepairsBothEpochs(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	low, high := newDialOrderPair(t)
	lowKey, highKey := low.dialer.id.Fingerprint(), high.dialer.id.Fingerprint()
	retired := space.ConnectRequest{Space: hubSpaceID, ConnectID: [16]byte{1}}
	next := space.ConnectRequest{Space: hubSpaceID, ConnectID: [16]byte{2}}
	const savedRoute = "127.0.0.1:8001"
	messageWorkerOK(t, high.responder.accept(ctx, lowKey, retired))
	messageWorkerOK(t, low.dialer.install(ctx, retired, savedRoute))
	requireMatchingPairing(t, retired, low, high)

	local, remote := low.dialer.h, high.dialer.h
	unpairUnheard(ctx, t, local, highKey)
	if err := high.responder.accept(ctx, lowKey, next); err == nil {
		t.Fatal("remote replaced its old pairing before learning it ended")
	}

	local.rearmSeen(ctx, []space.PersonStatus{{Workspaces: []space.WorkspaceStatus{{Workspace: highKey, Online: true}}}})
	pending, err := local.store.PeerMessages().PendingNotices(ctx, time.Now())
	messageWorkerOK(t, err)
	if len(pending) != 1 || pending[0].Attempts != 5 {
		t.Fatalf("roster did not re-arm the exhausted notice: %+v", pending)
	}
	oldID := deliverEndNotice(ctx, t, controlEnds{local, remote, lowKey, highKey})

	// The unpair detached it (#585): its operator connects through the
	// space on purpose before the space pairs the two again.
	_, err = local.store.LiftDetach(ctx, highKey)
	messageWorkerOK(t, err)
	messageWorkerOK(t, high.responder.accept(ctx, lowKey, next))
	messageWorkerOK(t, low.dialer.install(ctx, next, savedRoute))
	requireMatchingPairing(t, next, low, high)
	if bytes.Equal(oldID, pairingIDOf(ctx, t, local, highKey)) {
		t.Fatal("reconnection reused retired pairing")
	}
}

// unpairUnheard unpairs peer on h and spends its notice's five attempts,
// as if the peer was away for all of them.
func unpairUnheard(ctx context.Context, t *testing.T, h *Hub, peer string) {
	t.Helper()
	now := time.Now().UTC()
	audit, err := h.store.RecordOperatorAudit(ctx, store.OperatorAudit{
		Action: "contact unpair", MessageID: "rearm-unpair", Scope: peer, Result: store.AuditPending,
	})
	messageWorkerOK(t, err)
	ended, _, err := h.store.UnpairContact(ctx, store.ContactUnpair{
		OperationID: "rearm-unpair", Contact: peer, Confirm: peer, SeenEpoch: 1, AuditID: audit, At: now,
	})
	messageWorkerOK(t, err)
	notices := h.store.PeerMessages()
	for attempt := range 5 {
		_, err = notices.RecordNoticeAttempt(ctx, store.NoticeAttempt{
			Contact: peer, Gen: ended.Generation, Outcome: store.NoticeFailed, At: now.Add(time.Duration(attempt) * time.Second),
		})
		messageWorkerOK(t, err)
	}
	pending, err := notices.PendingNotices(ctx, now)
	messageWorkerOK(t, err)
	if len(pending) != 0 {
		t.Fatalf("exhausted notice is still scheduled: %+v", pending)
	}
}

// controlEnds are the two sides of a control session: local dials, remote
// serves, each named by its key.
type controlEnds struct {
	local, remote       *Hub
	localKey, remoteKey string
}

// deliverEndNotice runs one real control session between the ends and
// answers the pairing ID the dialing side held before it.
func deliverEndNotice(ctx context.Context, t *testing.T, ends controlEnds) []byte {
	t.Helper()
	localKey, remoteKey := ends.localKey, ends.remoteKey
	dialStore, err := ends.local.store.PeerMessages().AdmitControl(ctx, remoteKey)
	messageWorkerOK(t, err)
	serveStore, err := ends.remote.store.PeerMessages().AdmitControl(ctx, localKey)
	messageWorkerOK(t, err)
	oldID, err := dialStore.PairingID(ctx)
	messageWorkerOK(t, err)
	sent, received := make(chan []byte, 8), make(chan []byte, 8)
	observed := make(chan error, 1)
	go func() {
		_, err := (messaging.ControlSession{Frames: pipeFrames{ctx, received, sent}, Store: serveStore, Contact: localKey}).Serve(ctx)
		close(received)
		observed <- err
	}()
	result, err := (messaging.ControlSession{Frames: pipeFrames{ctx, sent, received}, Store: dialStore, Contact: remoteKey}).Dial(ctx)
	if err != nil && !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	messageWorkerOK(t, <-observed)
	if !result.Sent {
		t.Fatal("end notice was not sent")
	}
	return oldID
}

func pairingIDOf(ctx context.Context, t *testing.T, h *Hub, peer string) []byte {
	t.Helper()
	current, err := h.store.PeerMessages().AdmitControl(ctx, peer)
	messageWorkerOK(t, err)
	id, err := current.PairingID(ctx)
	messageWorkerOK(t, err)
	return id
}

// pipeFrames carries control frames between two sessions in memory.
type pipeFrames struct {
	ctx    context.Context
	output chan<- []byte
	input  <-chan []byte
}

func (f pipeFrames) Send(frame []byte) error {
	select {
	case f.output <- append([]byte(nil), frame...):
		return nil
	case <-f.ctx.Done():
		return f.ctx.Err()
	}
}

func (f pipeFrames) Recv() ([]byte, error) {
	select {
	case frame, open := <-f.input:
		if !open {
			return nil, io.EOF
		}
		return frame, nil
	case <-f.ctx.Done():
		return nil, f.ctx.Err()
	}
}
