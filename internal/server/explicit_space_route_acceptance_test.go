//go:build linux

package server

import (
	"encoding/json"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/personkey"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/spaceowner"
	"github.com/pairtask/pairtask/pairbook"
)

type directRelayFixture struct {
	a, b           autoNode
	epochA, epochB int64
	relay          *spaceRelayFixture
}

// Two directly paired machines on an actual isolated relay, with a signed
// active shared-space map. Publishing the space must not change the direct
// pairing or its direct address automatically.
func newDirectRelayFixture(t *testing.T) directRelayFixture {
	t.Helper()
	relay := newSpaceRelayFixture(t)
	directory := &autoDirectory{server: relay.server}
	dir := filepath.Join(t.TempDir(), "person")
	keys, err := personkey.Create(dir)
	operatorNoError(t, err)
	now := time.Now()
	_, _, err = personkey.CreateAnchor(dir, false, now.Add(-time.Hour))
	operatorNoError(t, err)
	me, err := spaceowner.Load(keys)
	operatorNoError(t, err)
	a, b := newAutoNode(t, directory, me, now), newAutoNode(t, directory, me, now)
	if a.key > b.key {
		a, b = b, a
	}
	epochA, epochB := establishDirectEdge(t, a, b)
	initial, err := spaceowner.NewSpace(me, spaceowner.Genesis{Space: autoSpaceID, Name: "Owner", Own: a.binding}, now)
	operatorNoError(t, err)
	initial.Bindings = append(initial.Bindings, b.binding)
	grants := initial.Grants
	initial.Grants = nil
	initial = pairbook.SignSpaceMap(keys.PersonKey(), initial.SpaceMap)
	for _, node := range []autoNode{a, b} {
		keepAutoMap(t, node, initial)
		startFixtureRelaySlots(t, node)
	}
	waitRelayRecords(t, relay)
	m := initial.SpaceMap
	m.Version++
	m.Grants = grants
	signed := pairbook.SignSpaceMap(keys.PersonKey(), m)
	for _, node := range []autoNode{a, b} {
		keepAutoMap(t, node, signed)
	}
	assertDirectTopologyEdge(t, a, b, epochA)
	assertDirectTopologyEdge(t, b, a, epochB)
	return directRelayFixture{a, b, epochA, epochB, relay}
}

func rawRouteStatus(t *testing.T, c protocol.PairingContactView) map[string]json.RawMessage {
	t.Helper()
	b, err := json.Marshal(c)
	operatorNoError(t, err)
	var out map[string]json.RawMessage
	operatorNoError(t, json.Unmarshal(b, &out))
	return out
}

func routeField(t *testing.T, c protocol.PairingContactView, key string) string {
	t.Helper()
	var text string
	if b := rawRouteStatus(t, c)[key]; len(b) > 0 {
		operatorNoError(t, json.Unmarshal(b, &text))
	}
	return text
}

func useSpaceRoute(t *testing.T, n, other autoNode, epoch int64, space, id string) sessionWire {
	t.Helper()
	fields := map[string]any{"contact_op": "use_space", "contact_key": other.key, "contact_epoch": epoch, "message_id": id}
	if space != "" {
		fields["contact_space"] = space
	}
	return managementCall(n.operatorFixture, "operator_contact", fields)
}

func sameDirectRoute(t *testing.T, n, other autoNode, before protocol.PairingContactView) {
	t.Helper()
	now := topologyContact(t, n, other)
	operatorEqual(t, "unchanged epoch", now.PairingEpoch, before.PairingEpoch)
	operatorEqual(t, "unchanged address", now.Destination, before.Destination)
	operatorEqual(t, "direct ownership", now.SpaceManaged, false)
}

// makeDirectRouteUnreachable simulates a stale direct address without
// changing the pairing or the shared signed space in the isolated fixture.
func makeDirectRouteUnreachable(t *testing.T, n, other autoNode) protocol.PairingContactView {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	operatorNoError(t, err)
	closed := l.Addr().String()
	operatorNoError(t, l.Close())
	_, err = n.db.Exec("UPDATE peer_contacts SET destination=?,destination_at=? WHERE identity_key=?", closed, time.Now().UTC().Format(time.RFC3339Nano), other.key)
	operatorNoError(t, err)
	n.h.PairingChanged()
	n.h.SyncMessages(other.key)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		c := topologyContact(t, n, other)
		if c.Destination == closed && c.Confirmed && c.Summary != nil && c.Summary.Sync.Failures > 0 && c.Summary.Sync.LastFailure != "" {
			return c
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("test did not observe the actual failed direct route")
	return protocol.PairingContactView{}
}

func TestDirectSpaceRouteRequiresExplicitSelectionAndPreservesPairing(t *testing.T) {
	f := newDirectRelayFixture(t)
	n, other := f.a, f.b
	before := topologyContact(t, n, other)
	if !before.Dials {
		n, other = other, n
		before = topologyContact(t, n, other)
	}
	if !before.Dials || strings.HasPrefix(before.Destination, "pairbook-relay:") {
		t.Fatalf("fixture needs dialling direct destination: %+v", before)
	}
	if got := routeField(t, before, "state"); got != "connected" {
		t.Errorf("confirmed healthy state = %q, want connected", got)
	}
	if len(rawRouteStatus(t, before)["available_through"]) != 0 {
		t.Error("healthy link unexpectedly offers repair route")
	}
	sameDirectRoute(t, n, other, before)
	before = makeDirectRouteUnreachable(t, n, other)
	if got := routeField(t, before, "state"); got != "unreachable" {
		t.Errorf("failed direct state = %q, want unreachable", got)
	}
	if got := routeField(t, before, "failing_address"); got != before.Destination {
		t.Errorf("failing address = %q, want %q", got, before.Destination)
	}
	fields := rawRouteStatus(t, before)
	var routes []struct {
		Space string `json:"space"`
		Name  string `json:"name"`
	}
	if len(fields["available_through"]) == 0 {
		t.Error("active shared-space route not listed")
	} else {
		operatorNoError(t, json.Unmarshal(fields["available_through"], &routes))
		if len(routes) != 1 || routes[0].Space != autoSpaceID {
			t.Errorf("wrong space choices: %+v", routes)
		}
	}
	sameDirectRoute(t, n, other, before)
	stale := useSpaceRoute(t, n, other, before.PairingEpoch+1, autoSpaceID, "stale-epoch")
	operatorEqual(t, "stale epoch refused", stale.text("code"), "epoch_moved")
	sameDirectRoute(t, n, other, before)
	wrong := useSpaceRoute(t, n, other, before.PairingEpoch, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "wrong-space")
	operatorEqual(t, "ungranted space refused", wrong.text("type"), "error")
	sameDirectRoute(t, n, other, before)
	pause := n.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpPause, ContactKey: other.key, MessageID: "pause-before-switch"})
	operatorEqual(t, "pause accepted", pause.Type, protocol.TypeOperatorContactResult)
	denied := useSpaceRoute(t, n, other, before.PairingEpoch, autoSpaceID, "paused-switch")
	operatorEqual(t, "paused switch refused", denied.text("code"), "paused")
	sameDirectRoute(t, n, other, before)
	resume := n.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpResume, ContactKey: other.key, MessageID: "resume-before-switch"})
	operatorEqual(t, "resume accepted", resume.Type, protocol.TypeOperatorContactResult)
	applied := useSpaceRoute(t, n, other, before.PairingEpoch, autoSpaceID, "explicit-switch")
	operatorEqual(t, "explicit switch accepted", applied.text("type"), protocol.TypeOperatorContactResult)
	got := topologyContact(t, n, other)
	operatorEqual(t, "selected relay", got.Destination, "pairbook-relay:"+autoSpaceID+"/"+fixtureRelayID+"/"+other.key)
	operatorEqual(t, "pairing ownership still direct", got.SpaceManaged, false)
	operatorEqual(t, "pairing epoch preserved", got.PairingEpoch, before.PairingEpoch)
	operatorEqual(t, "pairing remains confirmed", got.Confirmed, true)
	remoteReplyRoundTrip(t, []instantSide{{n.redeemOperatorFixture, other.key}, {other.redeemOperatorFixture, n.key}})
}

func TestExplicitLocalUnpairIsDistinctFromRemoteEndedAndDoesNotSwitch(t *testing.T) {
	f := newDirectRelayFixture(t)
	n, other := f.a, f.b
	before := topologyContact(t, n, other)
	remoteBefore := topologyContact(t, other, n)
	contactChange(t, n, other, protocol.ContactOpUnpair)
	local := topologyContact(t, n, other)
	operatorEqual(t, "local detached state", routeField(t, local, "state"), "unpaired")
	operatorEqual(t, "local detach actor", routeField(t, local, "unpaired_by"), "you")
	if routeField(t, local, "state_since") == "" {
		t.Error("missing local detach time")
	}
	operatorEqual(t, "local detached is not failing a route", routeField(t, local, "failing_address"), "")
	if local.UnpairedAt == nil || local.Confirmed {
		t.Fatalf("local pairing didn't end: %+v", local)
	}
	if remoteBefore.Dials {
		other.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpSync, ContactKey: n.key, MessageID: "learn-detach"})
	}
	var remote protocol.PairingContactView
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		remote = topologyContact(t, other, n)
		if remote.PeerState == "unpaired" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	operatorEqual(t, "remote observed explicit unpair", remote.PeerState, "unpaired")
	operatorEqual(t, "remote detached state", routeField(t, remote, "state"), "unpaired")
	operatorEqual(t, "remote detach actor", routeField(t, remote, "unpaired_by"), "them")
	if routeField(t, remote, "state_since") == "" {
		t.Error("missing remote detach time")
	}
	operatorEqual(t, "no implicit remote space takeover", remote.SpaceManaged, false)
	operatorEqual(t, "remote old epoch remains", remote.PairingEpoch, remoteBefore.PairingEpoch)
	refused := useSpaceRoute(t, n, other, before.PairingEpoch, autoSpaceID, "explicit-switch-peer-holds")
	operatorEqual(t, "remote direct ownership respected", refused.text("code"), "direct_held_remote")
	got := topologyContact(t, n, other)
	operatorEqual(t, "refusal preserves local epoch", got.PairingEpoch, before.PairingEpoch)
	if got.UnpairedAt == nil || got.Confirmed {
		t.Fatalf("refused switch revived old tombstone: %+v", got)
	}
	sameDirectRoute(t, other, n, remoteBefore)
}

// Explicitly unpairing a space-made contact is deliberate detach, not a
// transient connection failure. It stays detached until the operator
// explicitly chooses the still-granted space route.
func TestSpaceMadeExplicitUnpairWaitsForUseSpace(t *testing.T) {
	p := newAutoPair(t)
	n, other := p.low, p.high
	before := topologyContact(t, n, other)
	if !before.SpaceManaged || !before.Confirmed {
		t.Fatal("fixture did not establish a space-owned pairing")
	}
	contactChange(t, n, other, protocol.ContactOpUnpair)
	// The production scheduler retries after at least five seconds: wait
	// through a real retry opportunity, not only the immediate mutation.
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		if epoch := spaceContactEpoch(t, n, other); epoch != 0 {
			t.Fatalf("space silently reconnected after explicit detach: epoch %d", epoch)
		}
		time.Sleep(50 * time.Millisecond)
	}
	detached := topologyContact(t, n, other)
	operatorEqual(t, "explicit detach status", routeField(t, detached, "state"), "unpaired")
	if detached.UnpairedAt == nil || detached.Confirmed {
		t.Fatalf("not detached: %+v", detached)
	}
	// The still-valid grant is visible as an option, not a connection.
	var routes []struct {
		Space string `json:"space"`
	}
	operatorNoError(t, json.Unmarshal(rawRouteStatus(t, detached)["available_through"], &routes))
	if len(routes) != 1 || routes[0].Space != autoSpaceID {
		t.Fatalf("granted space unavailable after detach: %+v", routes)
	}
	applied := useSpaceRoute(t, n, other, detached.PairingEpoch, autoSpaceID, "connect-on-purpose")
	operatorEqual(t, "explicit connect accepted", applied.text("type"), protocol.TypeOperatorContactResult)
	awaitSpaceReconnect(t, n, other, before.PairingEpoch)
	remoteReplyRoundTrip(t, []instantSide{{n.redeemOperatorFixture, other.key}, {other.redeemOperatorFixture, n.key}})
}
