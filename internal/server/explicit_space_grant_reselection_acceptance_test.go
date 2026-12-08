//go:build linux

package server

import (
	"context"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
)

// After explicitly choosing a granting space without a working route,
// the operator can intentionally choose the other granting space instead.
// The first choice must not silently connect, and the second must work.
func TestExplicitIncomingConnectCanChangeSpaceChoice(t *testing.T) {
	p := newAutoPair(t)
	n, other := p.high, p.low
	const second = "ffffffffffffffffffffffffffffffff"
	m := p.current.SpaceMap
	m.Space = second
	m.Version = 1
	signed := pairbook.SignSpaceMap(p.keys.PersonKey(), m)
	for _, node := range []autoNode{n, other} {
		operatorNoError(t, node.st.PinSpace(context.Background(), space.Pin{Space: second, Owner: pairbook.KeyID(signed.Owner), Base: p.directory.server.URL, JoinedAt: time.Now()}))
		keepAutoMap(t, node, signed)
	}
	before := topologyContact(t, n, other)
	contactChange(t, n, other, protocol.ContactOpUnpair)
	detached := topologyContact(t, n, other)
	choose := useSpaceRoute(t, n, other, routeChoice{detached.PairingEpoch, second, "choose-unavailable-granted-space"})
	operatorEqual(t, "chosen space pending", choose.text("type"), protocol.TypeOperatorContactResult)
	other.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpSync, ContactKey: n.key, MessageID: "learn-before-choice"})
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		if epoch := spaceContactEpoch(t, n, other); epoch != 0 {
			t.Fatalf("first choice was not respected: epoch %d", epoch)
		}
		time.Sleep(50 * time.Millisecond)
	}
	chosen := useSpaceRoute(t, n, other, routeChoice{detached.PairingEpoch, autoSpaceID, "choose-working-granted-space"})
	operatorEqual(t, "replacement choice accepted", chosen.text("type"), protocol.TypeOperatorContactResult)
	awaitSpaceReconnect(t, n, other, before.PairingEpoch)
	remoteReplyRoundTrip(t, []instantSide{{n.redeemOperatorFixture, other.key}, {other.redeemOperatorFixture, n.key}})
}
