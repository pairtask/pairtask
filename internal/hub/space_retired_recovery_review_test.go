package hub

import (
	"bytes"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/internal/store"
	"github.com/pairtask/pairtask/pairbook"
)

func TestRenewedGrantRepairsEarlierSpaceRetirementWithoutPresence(t *testing.T) {
	f := newRetiredSpaceRecovery(t, "space")
	oldID := pairingIDOf(f.ctx, t, f.remote, f.localKey)
	next := space.ConnectRequest{Space: hubSpaceID, ConnectID: [16]byte{2}}
	responder := spaceResponder{h: f.local, id: f.local.identity}
	if err := responder.accept(f.ctx, f.remoteKey, next); err == nil {
		t.Fatal("the peer replaced its still-current pairing before learning it ended")
	}

	f.restoreSpaceGrant(t)
	due, err := f.remote.store.PeerMessages().PendingNotices(f.ctx, time.Now())
	messageWorkerOK(t, err)
	if len(due) != 1 {
		t.Fatalf("the renewed grant did not re-arm the earlier retirement without a presence signal: %+v", due)
	}
	deliverEndNotice(f.ctx, t, controlEnds{local: f.remote, remote: f.local, localKey: f.remoteKey, remoteKey: f.localKey})
	messageWorkerOK(t, responder.accept(f.ctx, f.remoteKey, next))
	messageWorkerOK(t, f.low.dialer.install(f.ctx, next, "127.0.0.1:8001"))
	newID := pairingIDOf(f.ctx, t, f.remote, f.localKey)
	if bytes.Equal(oldID, newID) || !bytes.Equal(newID, pairingIDOf(f.ctx, t, f.local, f.remoteKey)) {
		t.Fatal("the two workspaces did not settle on one new pairing")
	}
}

func TestRenewedGrantDoesNotUndoOperatorDetachOrBlock(t *testing.T) {
	for _, operation := range []string{"unpair", "block"} {
		t.Run(operation, func(t *testing.T) {
			f := newRetiredSpaceRecovery(t, operation)
			f.restoreSpaceGrant(t)
			skip, err := f.remote.skipDial(f.ctx, f.localKey)
			messageWorkerOK(t, err)
			messageSyncEqual(t, skip, true)
			confirmed, err := f.remote.store.PeerMessages().Confirmed(f.ctx, f.localKey)
			messageWorkerOK(t, err)
			messageSyncEqual(t, confirmed, false)
		})
	}
}

func newRetiredSpaceRecovery(t *testing.T, operation string) *routeFixture {
	t.Helper()
	f := newRouteFixture(t, routeCase{})
	at := time.Now().Add(-time.Minute)
	if operation == "space" {
		retired, err := f.remote.store.RetireSpaceContact(f.ctx, f.localKey, 1, at)
		messageWorkerOK(t, err)
		messageSyncEqual(t, retired, true)
	} else {
		id := "recovery-" + operation
		audit, err := f.remote.store.RecordOperatorAudit(f.ctx, store.OperatorAudit{
			Action: "contact " + operation, MessageID: id, Scope: f.localKey, Result: store.AuditPending,
		})
		messageWorkerOK(t, err)
		_, _, err = f.remote.store.UnpairContact(f.ctx, store.ContactUnpair{
			OperationID: id, Contact: f.localKey, Confirm: f.localKey, SeenEpoch: 1,
			AuditID: audit, At: at, Block: operation == "block",
		})
		messageWorkerOK(t, err)
	}
	f.exhaustRetirementNotice(t, at)
	return f
}

func (f *routeFixture) exhaustRetirementNotice(t *testing.T, at time.Time) {
	t.Helper()
	notices := f.remote.store.PeerMessages()
	due, err := notices.PendingNotices(f.ctx, time.Now())
	messageWorkerOK(t, err)
	messageSyncEqual(t, len(due), 1)
	for attempt := range 5 {
		_, err := notices.RecordNoticeAttempt(f.ctx, store.NoticeAttempt{
			Contact: f.localKey, Gen: due[0].Gen, Outcome: store.NoticeFailed, At: at.Add(time.Duration(attempt) * time.Second),
		})
		messageWorkerOK(t, err)
	}
	due, err = notices.PendingNotices(f.ctx, time.Now())
	messageWorkerOK(t, err)
	messageSyncEqual(t, len(due), 0)
}

func (f *routeFixture) restoreSpaceGrant(t *testing.T) {
	t.Helper()
	previous, _, found, err := f.remote.store.SpaceMap(f.ctx, hubSpaceID)
	messageWorkerOK(t, err)
	messageSyncEqual(t, found, true)
	next := previous.SpaceMap
	next.Version++
	next.IssuedAt, next.ExpiresAt = time.Now().UnixMilli(), time.Now().Add(time.Hour).UnixMilli()
	current := pairbook.SignSpaceMap(hubSpaceKey("retire owner"), next)
	messageWorkerOK(t, f.remote.KeepSpaceMap(f.ctx, hubSpaceID, current))
	if !f.remote.grants(hubSpaceID, f.remoteKey, f.localKey) {
		t.Fatal("fixture's verified map does not grant the two workspaces")
	}
	r := &spaceReconciler{dialing: map[string]bool{}, retry: map[string]dialWait{}}
	messageWorkerOK(t, r.pass(f.ctx, f.remote))
	r.wg.Wait()
	r.stopRetries()
}
