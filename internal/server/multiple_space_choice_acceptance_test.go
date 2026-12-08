//go:build linux

package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
)

// Two spaces grant both workspaces, but only the first has a published
// address in this fixture. A higher-key operator explicitly choosing the
// second must not authorize an incoming connection in the first.
func TestExplicitIncomingConnectCannotChooseAnotherGrant(t *testing.T) {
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
	contactChange(t, n, other, protocol.ContactOpUnpair)
	detached := topologyContact(t, n, other)
	var routes []protocol.SpaceRoute
	operatorNoError(t, json.Unmarshal(rawRouteStatus(t, detached)["available_through"], &routes))
	operatorEqual(t, "two granted choices", len(routes), 2)
	noChoice := useSpaceRoute(t, n, other, routeChoice{detached.PairingEpoch, "", "ambiguous-choice"})
	operatorEqual(t, "require explicit choice", noChoice.text("code"), "space_choice")
	selected := useSpaceRoute(t, n, other, routeChoice{detached.PairingEpoch, second, "explicit-second-space"})
	if selected.text("type") == "error" {
		// An explicit refusal is safer than silently authorizing another space.
		refused, err := n.st.SpaceRefused(context.Background(), other.key)
		operatorNoError(t, err)
		operatorEqual(t, "refusal preserves detach", refused, true)
	} else {
		operatorEqual(t, "Connect result", selected.text("type"), protocol.TypeOperatorContactResult)
	}
	// The other is the dialer and will learn the unpair, then may try its
	// lowest available space. It must not silently pick that other space.
	other.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpSync, ContactKey: n.key, MessageID: "learn-before-reconnect"})
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if epoch := spaceContactEpoch(t, n, other); epoch != 0 {
			t.Fatalf("Connect through %s silently reconnected using another granting space: epoch %d", second, epoch)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
