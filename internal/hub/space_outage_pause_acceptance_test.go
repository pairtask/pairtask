package hub

import (
	"context"
	"crypto"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/identity"
	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/peer/firstcontact"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/internal/store"
	"github.com/pairtask/pairtask/pairbook"
)

func TestSpaceOnlyPairingPausesAndReportsItsDirectory(t *testing.T) {
	f := newPausedSpaceFixture(t, addressPeer(t))
	f.loseOutageDirectory(t)

	snapshot, err := f.hub.pairingSnapshot(f.ctx)
	messageWorkerOK(t, err)
	c := findRouteContact(t, snapshot.Contacts, f.target)
	messageSyncEqual(t, c.State, "paused")
	messageSyncEqual(t, c.Confirmed, true)
	messageSyncEqual(t, c.UnpairedAt == nil, true)
	messageSyncEqual(t, c.PausedAt == nil, true)
	if c.StateSince == nil || !c.StateSince.Equal(time.UnixMilli(f.mapBefore.ExpiresAt)) {
		t.Fatalf("pause time = %v, want the map's expiry", c.StateSince)
	}
	if len(c.AvailableThrough) != 1 || c.AvailableThrough[0].Space != f.mapBefore.Space {
		t.Fatalf("available space routes = %+v, want %s", c.AvailableThrough, f.mapBefore.Space)
	}
	data, err := json.Marshal(c)
	messageWorkerOK(t, err)
	var wire struct {
		PausedReason string `json:"paused_reason"`
	}
	messageWorkerOK(t, json.Unmarshal(data, &wire))
	messageSyncEqual(t, wire.PausedReason, "pairbook_unreachable")
}

func TestSpaceOnlyPairingHoldsMessagesAndResumesAtSameEpoch(t *testing.T) {
	remote := addressPeer(t)
	f := newPausedSpaceFixture(t, remote)
	direct := remoteHubContact(t, f.hub, 31)
	f.loseOutageDirectory(t)
	if !f.hub.messagePins(direct) {
		t.Fatal("an unrelated direct pairing stopped accepting message sessions")
	}
	if f.hub.messagePins(f.target) {
		t.Fatal("a space-only pairing accepted an inbound message session while its map was lapsed")
	}

	row, err := f.hub.store.PeerMessages().Queue(f.ctx, signedSessionOutgoing(t, f.hub, f.target, "sent-during-space-outage", "Wait through the outage"))
	messageWorkerOK(t, err)
	messageSyncEqual(t, row.State, messaging.StateQueued)
	contact, found, err := f.hub.store.Contact(f.ctx, f.target)
	messageWorkerOK(t, err)
	messageSyncEqual(t, found, true)
	dialed := false
	f.hub.SetPairing(PairingConfig{Dial: func(context.Context, string) (net.Conn, error) {
		dialed = true
		return nil, errors.New("test dial")
	}})
	if _, _, err := f.hub.dialSession(f.ctx, contact); err == nil || dialed {
		t.Fatalf("paused contact attempted network delivery: dialed=%t err=%v", dialed, err)
	}

	delete(f.directory.fail, f.mapBefore.Space)
	f.refresh(t, true)
	f.reconcile(t, f.hub, f.epoch)
	if !f.hub.messagePins(f.target) {
		t.Fatal("current verified grant did not resume inbound message sessions")
	}
	f.deliverAfterOutage(t, contact, remote, row.ID)
}

func TestSpacePairingManualRetryReportsFailureThenResumes(t *testing.T) {
	f := newPausedSpaceFixture(t, addressPeer(t))
	f.loseOutageDirectory(t)
	out := f.retryOutageMaps(t)
	if out.OK || !strings.Contains(out.Error, "no such host") {
		t.Fatalf("offline retry outcome = %+v", out)
	}
	if f.hub.messagePins(f.target) {
		t.Fatal("a failed retry unpaused the pairing")
	}

	delete(f.directory.fail, f.mapBefore.Space)
	next := f.mapBefore.SpaceMap
	next.Version++
	next.IssuedAt, next.ExpiresAt = f.now.UnixMilli(), f.now.Add(time.Hour).UnixMilli()
	f.directory.maps[next.Space] = pairbook.SignSpaceMap(hubSpaceKey("retire owner"), next)
	out = f.retryOutageMaps(t)
	if !out.OK || out.Error != "" {
		t.Fatalf("successful retry outcome = %+v", out)
	}
	if !f.hub.messagePins(f.target) {
		t.Fatal("verified refresh from manual retry did not resume the pairing")
	}
	f.reconcile(t, f.hub, f.epoch)
}

func TestSpaceOnlyPairingKeepsWorkingThroughAnotherCurrentGrant(t *testing.T) {
	f := newPausedSpaceFixture(t, addressPeer(t))
	f.loseOutageDirectory(t)

	other := f.mapBefore.SpaceMap
	other.Space = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	other.IssuedAt, other.ExpiresAt = f.now.UnixMilli(), f.now.Add(time.Hour).UnixMilli()
	m := pairbook.SignSpaceMap(hubSpaceKey("retire owner"), other)
	pin := space.Pin{Space: m.Space, Owner: pairbook.KeyID(m.Owner), Base: hubDirectory, JoinedAt: f.now}
	messageWorkerOK(t, f.hub.store.PinSpace(f.ctx, pin))
	messageWorkerOK(t, f.hub.KeepSpaceMap(f.ctx, m.Space, m))
	if !f.hub.messagePins(f.target) {
		t.Fatal("the current second grant did not keep the pairing available")
	}
	snapshot, err := f.hub.pairingSnapshot(f.ctx)
	messageWorkerOK(t, err)
	messageSyncEqual(t, findRouteContact(t, snapshot.Contacts, f.target).State, "connected")
}

func newPausedSpaceFixture(t *testing.T, remote *peer.WorkspaceIdentity) *spaceOutageFixture {
	t.Helper()
	initial, _, _ := retireGrantFixture()
	f := &spaceOutageFixture{
		ctx: context.Background(), hub: newTestHub(t), now: time.UnixMilli(initial.IssuedAt),
		directory: &refusingMapDirectory{maps: map[string]pairbook.SignedSpaceMap{}, fail: map[string]error{}},
	}
	t.Cleanup(f.hub.authority.close)
	if problem := f.hub.loadIdentity(f.ctx); problem != "" {
		t.Fatal(problem)
	}
	f.hub.SetSpaceTiming(f.timing())
	f.hub.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) { return f.directory, nil }})
	m := initial.SpaceMap
	owner := hubSpaceKey("retire owner")
	lineage := identity.Lineage(m.People[0].Lineage)
	m.Bindings = nil
	for _, workspace := range []*peer.WorkspaceIdentity{f.hub.identity, remote} {
		claim := identity.Claim{Lineage: lineage, Epoch: 1, Workspace: workspace.Fingerprint(), At: f.now}.Signed(owner)
		accept := identity.Acceptance{Lineage: lineage, Epoch: 1, Person: pairbook.KeyID(m.People[0].Person), Workspace: workspace.Fingerprint(), At: f.now}
		sig, err := workspace.Sign(rand.Reader, accept.TBS(), crypto.Hash(0))
		messageWorkerOK(t, err)
		accept.Sig = sig
		m.Bindings = append(m.Bindings, pairbook.Binding{Claim: claim.Marshal(), Acceptance: accept.Marshal(), WorkspaceKey: workspace.PublicKey()})
	}
	pin := space.Pin{Space: m.Space, Owner: pairbook.KeyID(initial.Owner), Base: hubDirectory, JoinedAt: f.now}
	messageWorkerOK(t, f.hub.store.PinSpace(f.ctx, pin))
	f.self, f.target = f.hub.identity.Fingerprint(), remote.Fingerprint()
	f.epoch = retirementCandidate(t, f.hub, f.self, f.target)
	f.mapBefore = pairbook.SignSpaceMap(owner, m)
	f.directory.maps[m.Space] = f.mapBefore
	messageWorkerOK(t, f.hub.RefreshSpace(f.ctx, m.Space))
	if !f.hub.grants(m.Space, f.self, f.target) {
		t.Fatal("fixture did not grant the two actual workspace identities")
	}
	return f
}

func (f *spaceOutageFixture) loseOutageDirectory(t *testing.T) {
	t.Helper()
	f.directory.fail[f.mapBefore.Space] = errors.New("lookup pairbook.example: no such host")
	if err := f.hub.RefreshSpace(f.ctx, f.mapBefore.Space); err == nil {
		t.Fatal("expected the directory lookup to fail")
	}
	f.now = time.UnixMilli(f.mapBefore.ExpiresAt)
	f.lapse()
}

type outageRetryResult struct {
	Space string `json:"space"`
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

func (f *spaceOutageFixture) retryOutageMaps(t *testing.T) outageRetryResult {
	t.Helper()
	body, err := json.Marshal(map[string]string{"op": "map_retry", "contact": f.target})
	messageWorkerOK(t, err)
	var req protocol.SpaceRequest
	messageWorkerOK(t, json.Unmarshal(body, &req))
	op, refusal := f.hub.spaceOpFor(f.ctx, protocol.Message{MessageID: "retry-lapsed-space", SpaceRequest: &req})
	if refusal != nil {
		t.Fatal(refusal)
	}
	step, refusal := op(f.hub, f.ctx, req)
	if refusal != nil || step.job == nil {
		t.Fatalf("retry did not start a directory read: %+v", refusal)
	}
	result, err := step.job(f.ctx, f.ctx)
	messageWorkerOK(t, err)
	wire, err := json.Marshal(result)
	messageWorkerOK(t, err)
	var out struct {
		Retried []outageRetryResult `json:"retried"`
	}
	messageWorkerOK(t, json.Unmarshal(wire, &out))
	if len(out.Retried) != 1 || out.Retried[0].Space != f.mapBefore.Space {
		t.Fatalf("retry returned %s for %s", wire, f.mapBefore.Space)
	}
	return out.Retried[0]
}

func (f *spaceOutageFixture) deliverAfterOutage(t *testing.T, contact peer.Contact, remote *peer.WorkspaceIdentity, id string) {
	t.Helper()
	db, err := store.Open(t.TempDir() + "/remote.db")
	messageWorkerOK(t, err)
	t.Cleanup(func() { db.Close() })
	messageWorkerOK(t, db.InitIdentity(f.ctx, remote.Fingerprint()))
	_, err = db.InstallSpaceContact(f.ctx, peer.SpaceInstall{
		Contact: peer.Contact{IdentityKey: f.self, Name: "Local", Invited: true, EstablishedAt: f.now},
		Space:   f.mapBefore.Space, ConnectID: [16]byte{1}, PairingID: [32]byte{2}, Role: "joiner",
	})
	messageWorkerOK(t, err)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	messageWorkerOK(t, err)
	defer listener.Close()
	// Database setup can take longer than the delivery deadline under -race.
	ctx, cancel := context.WithTimeout(f.ctx, 5*time.Second)
	defer cancel()
	served := make(chan error, 1)
	go func() { served <- f.serveOutageMessages(ctx, listener, remote, db) }()
	f.hub.SetPairing(PairingConfig{Clock: func() time.Time { return f.now }, Dial: func(ctx context.Context, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", listener.Addr().String())
	}})
	result, live, err := f.hub.dialSession(ctx, contact)
	if live != nil {
		live.conn.Close()
		f.hub.releaseLive(f.target, live.link)
	}
	messageWorkerOK(t, err)
	messageWorkerOK(t, addressAwait(t, served))
	messageSyncEqual(t, result.Sent, 1)
	rows, _, err := db.PeerMessages().Page(ctx, f.self, 0, 10)
	messageWorkerOK(t, err)
	if len(rows) != 1 || rows[0].ID != id {
		t.Fatalf("peer received %+v, want queued message %s once", rows, id)
	}
}

func (f *spaceOutageFixture) serveOutageMessages(ctx context.Context, listener net.Listener, remote *peer.WorkspaceIdentity, db *store.Store) error {
	raw, err := listener.Accept()
	if err != nil {
		return err
	}
	defer raw.Close()
	clock := func() time.Time { return f.now }
	conn, err := firstcontact.ServerWith(ctx, raw, remote, clock, firstcontact.ServerOptions{MessagePins: func(fp string) bool { return fp == f.self }})
	if err != nil {
		return err
	}
	defer conn.Close()
	admitted, err := db.PeerMessages().Admit(ctx, f.self)
	if err != nil {
		return err
	}
	s := messaging.Session{Frames: conn.MessageFrames(ctx), Store: admitted, Contact: f.self, Now: clock}
	_, version, err := s.OpenServe(ctx)
	if err == nil && version >= messaging.LiveVersion {
		s.Version = version
		_, err = s.AnswerLive(false)
	}
	return err
}
