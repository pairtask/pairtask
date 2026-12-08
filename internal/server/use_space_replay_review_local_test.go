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

// A retried request ID is not a fresh operator choice. A later explicit
// Unpair must cancel a previously accepted pending Connect even if the
// transport retries that original request on the same tombstone epoch.
func TestExplicitSpaceConnectReplayCannotUndoLaterUnpair(t *testing.T) {
	p := newAutoPair(t)
	n, other := p.high, p.low
	const pendingSpace = "ffffffffffffffffffffffffffffffff"
	mapSecondGrant(t, p, pendingSpace)
	contactChange(t, n, other, protocol.ContactOpUnpair)
	detached := topologyContact(t, n, other)
	choice := routeChoice{detached.PairingEpoch, pendingSpace, "original-connect-id"}
	first := useSpaceRoute(t, n, other, choice)
	operatorEqual(t, "original Connect accepted", first.text("type"), protocol.TypeOperatorContactResult)
	chosen, exists, err := n.st.ConnectIntent(context.Background(), other.key)
	operatorNoError(t, err)
	operatorEqual(t, "pending choice exists", exists, true)
	operatorEqual(t, "chosen grant", chosen, pendingSpace)
	out := n.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpUnpair, ContactKey: other.key, ContactEpoch: detached.PairingEpoch, ContactConfirm: other.key, MessageID: "newer-unpair-id"})
	operatorEqual(t, "newer Unpair accepted", out.Type, protocol.TypeOperatorContactResult)
	assertNoConnectIntent(t, n, other)
	_ = useSpaceRoute(t, n, other, choice) // same transport operation, not another click
	assertNoConnectIntent(t, n, other)
}
func assertNoConnectIntent(t *testing.T, n, other autoNode) {
	t.Helper()
	space, exists, err := n.st.ConnectIntent(context.Background(), other.key)
	operatorNoError(t, err)
	if exists {
		t.Fatalf("a canceled Connect intent was restored: %s", space)
	}
	operatorEqual(t, "contact stays unpaired", spaceContactEpoch(t, n, other), int64(0))
}

func mapSecondGrant(t *testing.T, p autoPair, second string) {
	t.Helper()
	m := p.current.SpaceMap
	m.Space = second
	m.Version = 1
	signed := pairbook.SignSpaceMap(p.keys.PersonKey(), m)
	for _, node := range []autoNode{p.high, p.low} {
		operatorNoError(t, node.st.PinSpace(context.Background(), space.Pin{Space: second, Owner: pairbook.KeyID(signed.Owner), Base: p.directory.server.URL, JoinedAt: time.Now()}))
		keepAutoMap(t, node, signed)
	}
}
