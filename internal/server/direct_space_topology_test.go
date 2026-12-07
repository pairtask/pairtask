//go:build linux

package server

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer"
	"github.com/pairtask/pairtask/internal/personkey"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/spaceowner"
	"github.com/pairtask/pairtask/pairbook"
)

// The operator's topology: two direct endpoints (e.g. Desktop and
// sandbox on one physical machine), each also connected to a third
// machine by a shared space. Removing one endpoint from the space must
// not end the direct edge or the unrelated remaining space edge.
func TestDirectPairingSurvivesSharedSpaceRemoval(t *testing.T) {
	p := directSpaceFixture(t)
	epochA, epochB := establishDirectEdge(t, p.a, p.b)
	p.joinSpace(t)
	p.assertThirdPeer(t, true)
	assertDirectTopologyEdge(t, p.a, p.b, epochA)
	assertDirectTopologyEdge(t, p.b, p.a, epochB)

	p.removeA(t)
	waitAutoContact(t, p.a, p.c, false)
	waitAutoContact(t, p.c, p.a, false)
	assertDirectTopologyEdge(t, p.a, p.b, epochA)
	assertDirectTopologyEdge(t, p.b, p.a, epochB)
	waitAutoContact(t, p.b, p.c, true)
	waitAutoContact(t, p.c, p.b, true)
	remoteReplyRoundTrip(t, []instantSide{{p.a.redeemOperatorFixture, p.b.key}, {p.b.redeemOperatorFixture, p.a.key}})
}

type directTopology struct {
	a, b, c autoNode
	m       pairbook.SignedSpaceMap
	keys    *personkey.Keys
}

func (p directTopology) joinSpace(t *testing.T) {
	t.Helper()
	for _, n := range []autoNode{p.a, p.b, p.c} {
		keepAutoMap(t, n, p.m)
		publishTopologyAddress(t, n)
	}
}

func (p directTopology) assertThirdPeer(t *testing.T, want bool) {
	t.Helper()
	// The first automatic dial can race another node's map/address
	// publication. The production retry starts after five seconds;
	// a three-node race run must allow that retry to converge.
	for _, edge := range [][2]autoNode{{p.a, p.c}, {p.c, p.a}, {p.b, p.c}, {p.c, p.b}} {
		waitAutoContactFor(t, autoContactWait{edge[0], edge[1], want, 30 * time.Second})
	}
}

func (p directTopology) removeA(t *testing.T) {
	t.Helper()
	// The owner withdraws only a's workspace from the signed space map.
	m := p.m
	m.Bindings = slices.DeleteFunc(m.Bindings, func(binding pairbook.Binding) bool {
		return pairbook.KeyID(binding.WorkspaceKey) == p.a.key
	})
	m.Version++
	m = pairbook.SignSpaceMap(p.keys.PersonKey(), m.SpaceMap)
	for _, n := range []autoNode{p.a, p.b, p.c} {
		keepAutoMap(t, n, m)
	}
}

func directSpaceFixture(t *testing.T) directTopology {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "person")
	keys, err := personkey.Create(dir)
	operatorNoError(t, err)
	now := time.Now()
	_, _, err = personkey.CreateAnchor(dir, false, now.Add(-time.Hour))
	operatorNoError(t, err)
	me, err := spaceowner.Load(keys)
	operatorNoError(t, err)
	d := &autoDirectory{addresses: map[string]pairbook.SignedAddress{}, entered: make(chan struct{}, 1)}
	d.serve(t)
	a, b, c := newAutoNode(t, d, me, now), newAutoNode(t, d, me, now), newAutoNode(t, d, me, now)
	m, err := spaceowner.NewSpace(me, spaceowner.Genesis{Space: autoSpaceID, Name: "Owner", Own: a.binding}, now)
	operatorNoError(t, err)
	m.Bindings = append(m.Bindings, b.binding, c.binding)
	return directTopology{a: a, b: b, c: c, m: pairbook.SignSpaceMap(keys.PersonKey(), m.SpaceMap), keys: keys}
}

func establishDirectEdge(t *testing.T, a, b autoNode) (int64, int64) {
	t.Helper()
	code := pairingOpen(b.operatorFixture).Code
	redeemReply(t, redeemCommand(a.redeemOperatorFixture, "local-direct", b.endpoint, code))
	row := awaitRedeemState(t, a.redeemOperatorFixture, "local-direct", peer.JoinAwaitingAcceptance)
	settleSnapshot(t, pairingCommand(b.operatorFixture, "accept", row.Joiner))
	settleSchedule(t, a.redeemOperatorFixture, row.OperationID)
	awaitSettleConfirmed(t, a.redeemOperatorFixture, row.OperationID)
	waitAutoContact(t, a, b, true)
	waitAutoContact(t, b, a, true)
	return topologyContact(t, a, b).PairingEpoch, topologyContact(t, b, a).PairingEpoch
}

func topologyContact(t *testing.T, n, other autoNode) protocol.PairingContactView {
	t.Helper()
	return settleContact(t, settleSnapshot(t, pairingCommand(n.operatorFixture, "status", "")), other.key)
}

func assertDirectTopologyEdge(t *testing.T, n, other autoNode, epoch int64) {
	t.Helper()
	c := topologyContact(t, n, other)
	operatorEqual(t, "direct ownership", c.SpaceManaged, false)
	operatorEqual(t, "still confirmed", c.Confirmed, true)
	operatorEqual(t, "unchanged epoch", c.PairingEpoch, epoch)
}

func publishTopologyAddress(t *testing.T, n autoNode) {
	t.Helper()
	req := protocol.SpaceRequest{Op: protocol.SpaceOpMapAddress, Space: autoSpaceID, Addresses: []string{n.endpoint}, ValidFor: time.Hour.Milliseconds()}
	out := n.send(protocol.Message{Type: protocol.TypeOperatorSpace, SpaceRequest: &req, MessageID: "publish-address"})
	if out.SpaceResult == nil {
		t.Fatalf("publish %s: %s %s", n.key, out.Code, out.Detail)
	}
}
