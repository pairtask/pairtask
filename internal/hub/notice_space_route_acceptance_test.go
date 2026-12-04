package hub

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"net"
	"slices"
	"testing"

	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
)

// hostingDirectory says every node hosts at addr.
type hostingDirectory struct {
	space.MapDirectory
	addr string
}

func (d hostingDirectory) MapAddress(context.Context, space.Pin, ed25519.PublicKey) (pairbook.SignedAddress, error) {
	return pairbook.SignedAddress{Address: pairbook.Address{Addrs: []string{d.addr}}}, nil
}

// #531: the side that answered a space connect keeps no address for the
// peer. Its notice goes where the space says the peer is now, for that
// session only; with no route in the space, it waits as before.
func TestNoticeSpaceRouteAcceptanceResponderReachesThePeer(t *testing.T) {
	ctx := context.Background()
	low, high := newDialOrderPair(t)
	lowKey := low.dialer.id.Fingerprint()
	req := space.ConnectRequest{Space: hubSpaceID, ConnectID: [16]byte{1}}
	messageWorkerOK(t, high.responder.accept(ctx, lowKey, req))
	messageWorkerOK(t, low.dialer.install(ctx, req, "127.0.0.1:8001"))
	responder := high.dialer.h
	responder.SetPairing(PairingConfig{Dial: func(context.Context, string) (net.Conn, error) { return nil, net.ErrClosed }})

	requireNoAddress(t, responder, lowKey)
	if _, _, ok := responder.noticeContact(ctx, lowKey); ok {
		t.Fatal("a route with none in the space")
	}

	const where = "10.0.0.9:7445"
	responder.SetSpaces(SpaceConfig{Maps: func(string, crypto.Signer) (space.MapDirectory, error) {
		return hostingDirectory{addr: where}, nil
	}})
	_, routes, ok := responder.noticeContact(ctx, lowKey)
	if !ok {
		t.Fatal("no notice route with one in the space")
	}
	if !slices.Equal(routes, []string{where}) {
		t.Fatalf("notice routes = %v, want the space's %s", routes, where)
	}
	stored, _, err := responder.store.Contact(ctx, lowKey)
	messageWorkerOK(t, err)
	if stored.Destination != "" {
		t.Fatalf("the space's route was stored: %q", stored.Destination)
	}
}

// requireNoAddress: h holds contact peer with no saved address.
func requireNoAddress(t *testing.T, h *Hub, peer string) {
	t.Helper()
	c, found, err := h.store.Contact(context.Background(), peer)
	messageWorkerOK(t, err)
	if !found {
		t.Fatal("no contact")
	}
	if c.Destination != "" {
		t.Fatalf("the responder keeps an address: %q", c.Destination)
	}
}
