package hub

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

func TestSpaceOutagePeerLearnsHoldOnNormalSync(t *testing.T) {
	f := newRouteFixture(t, routeCase{})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	f.ctx = ctx
	before, active := f.local.SpaceAuthority(hubSpaceID)
	if !active || !f.remote.messagePins(f.localKey) {
		t.Fatal("fixture starts without a current space grant")
	}
	lapsed := time.UnixMilli(before.ExpiresAt)
	f.local.SetSpaceTiming(SpaceTiming{Now: func() time.Time { return lapsed }, After: realSpaceTiming().After})
	f.local.authority.noteRefresh(spaceKey(hubSpaceID), errors.New("directory unreachable"))

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	messageWorkerOK(t, err)
	defer listener.Close()
	go f.serveSpaceSync(listener)
	dials := 0
	f.remote.SetPairing(PairingConfig{Dial: func(ctx context.Context, _ string) (net.Conn, error) {
		dials++
		return (&net.Dialer{}).DialContext(ctx, "tcp", listener.Addr().String())
	}})
	f.remote.syncContact(f.ctx, f.localKey)
	snapshot, err := f.remote.pairingSnapshot(f.ctx)
	messageWorkerOK(t, err)
	view := findRouteContact(t, snapshot.Contacts, f.localKey)
	if view.PeerState != protocol.LinkPaused {
		t.Fatalf("the peer did not learn the pause during %d dial attempts: %+v", dials, view.Summary.Sync)
	}
	messageSyncEqual(t, view.State, protocol.LinkPaused)
}

func (f *routeFixture) serveSpaceSync(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		go f.serveSpaceHeldPeer(conn)
	}
}
