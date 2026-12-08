//go:build linux

package server

import (
	"encoding/json"
	"net"
	"path/filepath"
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
	startGrantedRelayMap(t, relay, relayMapInput{me, keys, a, b, now})
	assertDirectTopologyEdge(t, a, b, epochA)
	assertDirectTopologyEdge(t, b, a, epochB)
	return directRelayFixture{a, b, epochA, epochB, relay}
}

type relayMapInput struct {
	me   spaceowner.Me
	keys *personkey.Keys
	a, b autoNode
	now  time.Time
}

func startGrantedRelayMap(t *testing.T, relay *spaceRelayFixture, in relayMapInput) {
	t.Helper()
	initial, err := spaceowner.NewSpace(in.me, spaceowner.Genesis{Space: autoSpaceID, Name: "Owner", Own: in.a.binding}, in.now)
	operatorNoError(t, err)
	initial.Bindings = append(initial.Bindings, in.b.binding)
	grants := initial.Grants
	initial.Grants = nil
	initial = pairbook.SignSpaceMap(in.keys.PersonKey(), initial.SpaceMap)
	for _, node := range []autoNode{in.a, in.b} {
		keepAutoMap(t, node, initial)
		startFixtureRelaySlots(t, node)
	}
	waitRelayRecords(t, relay)
	m := initial.SpaceMap
	m.Version++
	m.Grants = grants
	signed := pairbook.SignSpaceMap(in.keys.PersonKey(), m)
	for _, node := range []autoNode{in.a, in.b} {
		keepAutoMap(t, node, signed)
	}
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

type routeChoice struct {
	epoch     int64
	space, id string
}

func useSpaceRoute(t *testing.T, n, other autoNode, choice routeChoice) sessionWire {
	t.Helper()
	fields := map[string]any{"contact_op": "use_space", "contact_key": other.key, "contact_epoch": choice.epoch, "message_id": choice.id}
	if choice.space != "" {
		fields["contact_space"] = choice.space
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
		if routeFailureObserved(c, closed) {
			return c
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("test did not observe the actual failed direct route")
	return protocol.PairingContactView{}
}

func routeFailureObserved(c protocol.PairingContactView, dest string) bool {
	if c.Destination != dest || !c.Confirmed {
		return false
	}
	if c.Summary == nil {
		return false
	}
	return c.Summary.Sync.Failures > 0 && c.Summary.Sync.LastFailure != ""
}
