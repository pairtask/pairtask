package hub

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"errors"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/firstcontact"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/internal/store"
	"github.com/pairtask/pairtask/pairbook"
)

// routeListDirectory publishes addresses for every node.
type routeListDirectory struct {
	space.MapDirectory
	addresses []string
}

func (d routeListDirectory) MapAddress(context.Context, space.Pin, ed25519.PublicKey) (pairbook.SignedAddress, error) {
	return pairbook.SignedAddress{Address: pairbook.Address{Addrs: d.addresses}}, nil
}

// #531 end to end (fixture by codex-1): the responder unpairs, the peer
// only serves and never dials, and the space publishes the peer's routes.
// The notice reaches it at the first route that answers, within one
// attempt, and the peer persists the unpair.
func TestNoticeSpaceRouteAcceptanceDeliversToAPeerThatNeverDials(t *testing.T) {
	for _, tc := range []routeCase{
		{name: "one published route", addresses: []string{liveRoute}},
		{name: "first published route unreachable", addresses: []string{staleRoute, liveRoute}},
		{name: "first published route times out", addresses: []string{staleRoute, liveRoute}, stall: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRouteFixture(t, tc)
			n := f.unpair()
			f.deliver(n)
			f.requireDelivered(n)
		})
	}
}

const (
	liveRoute  = "127.0.0.1:8002"
	staleRoute = "127.0.0.1:8003"
)

// routeCase is the routes the space publishes, and whether a dead one
// stalls until its deadline instead of failing at once.
type routeCase struct {
	name      string
	addresses []string
	stall     bool
}

type controlObserved struct {
	result messaging.ControlResult
	err    error
}

// routeFixture is a responder (local) holding no address for a peer
// (remote) that only serves, as the space connect left them.
type routeFixture struct {
	t                   *testing.T
	ctx                 context.Context
	tc                  routeCase
	low                 dialOrderNode
	local, remote       *Hub
	localKey, remoteKey string
	dialed              []string
	result              chan controlObserved
}

func newRouteFixture(t *testing.T, tc routeCase) *routeFixture {
	t.Helper()
	low, high := newDialOrderPair(t)
	// Fixture setup uses two real stores, and can be slow under -race.
	// Keep its deadline independent of the actual notice-delivery budget.
	setup, finishSetup := context.WithTimeout(context.Background(), 30*time.Second)
	defer finishSetup()
	f := &routeFixture{t: t, tc: tc, low: low, local: high.dialer.h, remote: low.dialer.h,
		localKey: high.dialer.id.Fingerprint(), remoteKey: low.dialer.id.Fingerprint(), result: make(chan controlObserved, 1)}
	req := space.ConnectRequest{Space: hubSpaceID, ConnectID: [16]byte{1}}
	messageWorkerOK(t, high.responder.accept(setup, f.remoteKey, req))
	messageWorkerOK(t, low.dialer.install(setup, req, "127.0.0.1:8001"))
	requireMatchingPairing(t, req, low, high)
	f.local.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) {
		return routeListDirectory{addresses: tc.addresses}, nil
	}})
	f.local.SetPairing(PairingConfig{Dial: f.dial})
	c, ok, err := f.local.store.Contact(setup, f.remoteKey)
	messageWorkerOK(t, err)
	if !ok || c.Destination != "" {
		t.Fatalf("responder does not start with an address: %+v", c)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	t.Cleanup(cancel)
	f.ctx = ctx
	return f
}

// dial reaches the serving peer at the live route only; a dead one fails
// at once or, stalling, when its deadline passes.
func (f *routeFixture) dial(dialContext context.Context, address string) (net.Conn, error) {
	f.dialed = append(f.dialed, address)
	if address == liveRoute {
		client, server := net.Pipe()
		go f.serve(server)
		return client, nil
	}
	if f.tc.stall {
		<-dialContext.Done()
		return nil, dialContext.Err()
	}
	return nil, errors.New("fixture endpoint unavailable")
}

// serve is the peer's side of one control session.
func (f *routeFixture) serve(server net.Conn) {
	defer server.Close()
	conn, err := firstcontact.ServerWith(f.ctx, server, f.low.dialer.id, time.Now, firstcontact.ServerOptions{ControlPins: f.remote.controlPins})
	if err != nil {
		f.result <- controlObserved{err: err}
		return
	}
	defer conn.Close()
	admitted, err := f.remote.admitControl(f.ctx, f.localKey)
	if err != nil {
		f.result <- controlObserved{err: err}
		return
	}
	run, err := (messaging.ControlSession{Frames: conn.MessageFrames(f.ctx), Store: admitted, Contact: f.localKey}).Serve(f.ctx)
	f.result <- controlObserved{result: run, err: err}
}

// unpair ends the pairing on the responder and answers its one notice.
func (f *routeFixture) unpair() store.NoticeDue {
	f.t.Helper()
	const operation = "route-unpair"
	now := time.Now()
	audit, err := f.local.store.RecordOperatorAudit(f.ctx, store.OperatorAudit{
		Action: "contact unpair", MessageID: operation, Scope: f.remoteKey, Result: store.AuditPending,
	})
	messageWorkerOK(f.t, err)
	_, _, err = f.local.store.UnpairContact(f.ctx, store.ContactUnpair{
		OperationID: operation, Contact: f.remoteKey, Confirm: f.remoteKey, SeenEpoch: 1, AuditID: audit, At: now,
	})
	messageWorkerOK(f.t, err)
	due, err := f.local.store.PeerMessages().PendingNotices(f.ctx, now)
	messageWorkerOK(f.t, err)
	if len(due) != 1 {
		f.t.Fatalf("queued notices: %+v", due)
	}
	return due[0]
}

// deliver runs one notice attempt; a stalling case gets a short overall
// budget, which the dead route must not use up.
func (f *routeFixture) deliver(n store.NoticeDue) {
	ctx := f.ctx
	if f.tc.stall {
		var finish context.CancelFunc
		ctx, finish = context.WithTimeout(f.ctx, 2*time.Second)
		defer finish()
	}
	f.local.deliverNotice(ctx, n)
}

// requireDelivered: every route was tried in order up to the live one, the
// peer persisted the unpair, nothing is pending, and one attempt counted.
func (f *routeFixture) requireDelivered(n store.NoticeDue) {
	f.t.Helper()
	if !slices.Equal(f.dialed, f.tc.addresses) {
		f.t.Fatalf("dialed %v, want %v", f.dialed, f.tc.addresses)
	}
	f.requirePersisted()
	pending, err := f.local.store.PeerMessages().PendingNotices(f.ctx, time.Now())
	messageWorkerOK(f.t, err)
	if len(pending) != 0 {
		f.t.Fatalf("unpair stayed pending: %+v", pending)
	}
	attempt, err := f.local.store.PeerMessages().Notice(f.ctx, f.remoteKey, n.Gen)
	messageWorkerOK(f.t, err)
	if attempt.Attempts != 1 {
		f.t.Fatalf("notice attempts: got %d, want 1", attempt.Attempts)
	}
}

func (f *routeFixture) requirePersisted() {
	f.t.Helper()
	select {
	case got := <-f.result:
		messageWorkerOK(f.t, got.err)
		if !got.result.Received || !got.result.ClosedByUnpair {
			f.t.Fatalf("remote did not persist the unpair: %+v", got.result)
		}
	case <-f.ctx.Done():
		f.t.Fatal(f.ctx.Err())
	}
}

// A space's route is used only while its current map grants the pair: a
// revoked grant gives no route and asks the directory nothing.
func TestNoticeSpaceRouteAcceptanceRequiresACurrentGrant(t *testing.T) {
	ctx := context.Background()
	low, high := newDialOrderPair(t)
	local := high.dialer.h
	peerKey := low.dialer.id.Fingerprint()
	req := space.ConnectRequest{Space: hubSpaceID, ConnectID: [16]byte{1}}
	messageWorkerOK(t, high.responder.accept(ctx, peerKey, req))
	local.SetPairing(PairingConfig{Dial: func(context.Context, string) (net.Conn, error) {
		return nil, net.ErrClosed
	}})
	lookups := 0
	local.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) {
		lookups++
		return routeListDirectory{addresses: []string{"127.0.0.1:8002"}}, nil
	}})
	if _, _, ok := local.noticeContact(ctx, peerKey); !ok {
		t.Fatal("the current grant did not resolve the route")
	}
	old, _, _, err := local.store.SpaceMap(ctx, hubSpaceID)
	messageWorkerOK(t, err)
	next := old.SpaceMap
	next.Version++
	next.Grants = nil
	owner := hubSpaceKey("retire owner")
	messageWorkerOK(t, local.KeepSpaceMap(ctx, hubSpaceID, pairbook.SignSpaceMap(owner, next)))
	if _, _, ok := local.noticeContact(ctx, peerKey); ok {
		t.Fatal("the revoked grant still resolved a route")
	}
	if lookups != 1 {
		t.Fatalf("revoked grant performed a directory lookup: %d total", lookups)
	}
}
