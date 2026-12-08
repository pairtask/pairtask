//go:build linux

package server

import (
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestExplicitLocalUnpairIsDistinctFromRemoteEndedAndDoesNotSwitch(t *testing.T) {
	f := newDirectRelayFixture(t)
	n, other := f.a, f.b
	before := topologyContact(t, n, other)
	remoteBefore := topologyContact(t, other, n)
	contactChange(t, n, other, protocol.ContactOpUnpair)
	assertLocalDetach(t, topologyContact(t, n, other))
	if remoteBefore.Dials {
		other.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpSync, ContactKey: n.key, MessageID: "learn-detach"})
	}
	remote := waitForRemoteDetach(t, other, n, 15*time.Second)
	operatorEqual(t, "remote observed explicit unpair", remote.PeerState, "unpaired")
	operatorEqual(t, "remote detached state", routeField(t, remote, "state"), "unpaired")
	operatorEqual(t, "remote detach actor", routeField(t, remote, "unpaired_by"), "them")
	if routeField(t, remote, "state_since") == "" {
		t.Error("missing remote detach time")
	}
	operatorEqual(t, "no implicit remote space takeover", remote.SpaceManaged, false)
	operatorEqual(t, "remote old epoch remains", remote.PairingEpoch, remoteBefore.PairingEpoch)
	refused := useSpaceRoute(t, n, other, routeChoice{before.PairingEpoch, autoSpaceID, "explicit-switch-peer-holds"})
	operatorEqual(t, "remote direct ownership respected", refused.text("code"), "direct_held_remote")
	got := topologyContact(t, n, other)
	operatorEqual(t, "refusal preserves local epoch", got.PairingEpoch, before.PairingEpoch)
	if got.UnpairedAt == nil || got.Confirmed {
		t.Fatalf("refused switch revived old tombstone: %+v", got)
	}
	sameDirectRoute(t, other, n, remoteBefore)
}

func assertLocalDetach(t *testing.T, local protocol.PairingContactView) {
	t.Helper()
	operatorEqual(t, "local detached state", routeField(t, local, "state"), "unpaired")
	operatorEqual(t, "local detach actor", routeField(t, local, "unpaired_by"), "you")
	if routeField(t, local, "state_since") == "" {
		t.Error("missing local detach time")
	}
	operatorEqual(t, "local detached is not failing a route", routeField(t, local, "failing_address"), "")
	if local.UnpairedAt == nil || local.Confirmed {
		t.Fatalf("local pairing didn't end: %+v", local)
	}
}
func waitForRemoteDetach(t *testing.T, other, n autoNode, timeout time.Duration) protocol.PairingContactView {
	t.Helper()
	var remote protocol.PairingContactView
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		remote = topologyContact(t, other, n)
		if remote.PeerState == "unpaired" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	return remote
}
