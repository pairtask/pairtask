//go:build linux

package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestDirectSpaceRouteRequiresExplicitSelectionAndPreservesPairing(t *testing.T) {
	f := newDirectRelayFixture(t)
	n, other := f.a, f.b
	before := topologyContact(t, n, other)
	if !before.Dials {
		n, other = other, n
		before = topologyContact(t, n, other)
	}
	assertHealthyDirectRoute(t, before)
	sameDirectRoute(t, n, other, before)
	before = makeDirectRouteUnreachable(t, n, other)
	assertUnreachableRoute(t, before)
	sameDirectRoute(t, n, other, before)
	assertRouteSelectionRefusals(t, n, other, before)
	applied := useSpaceRoute(t, n, other, routeChoice{before.PairingEpoch, autoSpaceID, "explicit-switch"})
	operatorEqual(t, "explicit switch accepted", applied.text("type"), protocol.TypeOperatorContactResult)
	got := topologyContact(t, n, other)
	operatorEqual(t, "selected relay", got.Destination, "pairbook-relay:"+autoSpaceID+"/"+fixtureRelayID+"/"+other.key)
	operatorEqual(t, "pairing ownership still direct", got.SpaceManaged, false)
	operatorEqual(t, "pairing epoch preserved", got.PairingEpoch, before.PairingEpoch)
	operatorEqual(t, "pairing remains confirmed", got.Confirmed, true)
	remoteReplyRoundTrip(t, []instantSide{{n.redeemOperatorFixture, other.key}, {other.redeemOperatorFixture, n.key}})
}

func assertHealthyDirectRoute(t *testing.T, before protocol.PairingContactView) {
	t.Helper()
	if !before.Dials || strings.HasPrefix(before.Destination, "pairbook-relay:") {
		t.Fatalf("fixture needs dialling direct destination: %+v", before)
	}
	operatorEqual(t, "confirmed healthy state", routeField(t, before, "state"), "connected")
	if len(rawRouteStatus(t, before)["available_through"]) != 0 {
		t.Error("healthy link unexpectedly offers repair route")
	}
}
func assertUnreachableRoute(t *testing.T, before protocol.PairingContactView) {
	t.Helper()
	operatorEqual(t, "failed direct state", routeField(t, before, "state"), "unreachable")
	operatorEqual(t, "failing address", routeField(t, before, "failing_address"), before.Destination)
	assertSingleGrantedRoute(t, before)
}
func assertSingleGrantedRoute(t *testing.T, c protocol.PairingContactView) {
	t.Helper()
	raw := rawRouteStatus(t, c)["available_through"]
	if len(raw) == 0 {
		t.Fatal("active shared-space route not listed")
	}
	var routes []protocol.SpaceRoute
	operatorNoError(t, json.Unmarshal(raw, &routes))
	if len(routes) != 1 || routes[0].Space != autoSpaceID {
		t.Fatalf("wrong space choices: %+v", routes)
	}
}
func assertRouteSelectionRefusals(t *testing.T, n, other autoNode, before protocol.PairingContactView) {
	t.Helper()
	stale := useSpaceRoute(t, n, other, routeChoice{before.PairingEpoch + 1, autoSpaceID, "stale-epoch"})
	operatorEqual(t, "stale epoch refused", stale.text("code"), "epoch_moved")
	sameDirectRoute(t, n, other, before)
	wrong := useSpaceRoute(t, n, other, routeChoice{before.PairingEpoch, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "wrong-space"})
	operatorEqual(t, "ungranted space refused", wrong.text("type"), "error")
	sameDirectRoute(t, n, other, before)
	pause := n.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpPause, ContactKey: other.key, MessageID: "pause-before-switch"})
	operatorEqual(t, "pause accepted", pause.Type, protocol.TypeOperatorContactResult)
	denied := useSpaceRoute(t, n, other, routeChoice{before.PairingEpoch, autoSpaceID, "paused-switch"})
	operatorEqual(t, "paused switch refused", denied.text("code"), "paused")
	sameDirectRoute(t, n, other, before)
	resume := n.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpResume, ContactKey: other.key, MessageID: "resume-before-switch"})
	operatorEqual(t, "resume accepted", resume.Type, protocol.TypeOperatorContactResult)
}
