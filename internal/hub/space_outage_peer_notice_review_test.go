package hub

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/firstcontact"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestSpaceOutagePeerLearnsHoldOnControlSession(t *testing.T) {
	f := newRouteFixture(t, routeCase{})
	before, active := f.local.SpaceAuthority(hubSpaceID)
	if !active || !f.remote.messagePins(f.localKey) {
		t.Fatal("fixture starts without a current space grant")
	}
	lapsed := time.UnixMilli(before.ExpiresAt)
	f.local.SetSpaceTiming(SpaceTiming{Now: func() time.Time { return lapsed }, After: realSpaceTiming().After})
	f.local.authority.noteRefresh(spaceKey(hubSpaceID), errors.New("directory unreachable"))
	if f.local.messagePins(f.remoteKey) || !f.remote.messagePins(f.localKey) {
		t.Fatal("only the workspace that lost the directory should initially hold the link")
	}

	f.remote.SetPairing(PairingConfig{Dial: f.dialSpaceHeldPeer})
	c, found, err := f.remote.store.Contact(f.ctx, f.localKey)
	messageWorkerOK(t, err)
	if !found || c.Destination == "" {
		t.Fatal("the current workspace has no route to the held workspace")
	}
	_, err = f.remote.dialControl(f.ctx, c, []string{c.Destination})
	messageWorkerOK(t, err)
	select {
	case got := <-f.result:
		messageWorkerOK(t, got.err)
		if !got.result.Sent {
			t.Error("the held workspace sent no state over the authenticated control session")
		}
	case <-f.ctx.Done():
		t.Fatal("the held workspace did not finish the control session")
	}
	snapshot, err := f.remote.pairingSnapshot(f.ctx)
	messageWorkerOK(t, err)
	view := findRouteContact(t, snapshot.Contacts, f.localKey)
	messageSyncEqual(t, view.PeerState, protocol.LinkPaused)
	messageSyncEqual(t, view.State, protocol.LinkPaused)
	messageSyncEqual(t, view.Confirmed, true)
}

func (f *routeFixture) dialSpaceHeldPeer(context.Context, string) (net.Conn, error) {
	client, server := net.Pipe()
	go f.serveSpaceHeldPeer(server)
	return client, nil
}

func (f *routeFixture) serveSpaceHeldPeer(raw net.Conn) {
	defer raw.Close()
	opts := firstcontact.ServerOptions{MessagePins: f.local.messagePins, ControlPins: f.local.controlPins}
	conn, err := firstcontact.ServerWith(f.ctx, raw, f.local.identity, time.Now, opts)
	if err != nil {
		return // the automatic hold refuses the ordinary message handshake
	}
	defer conn.Close()
	admitted, err := f.local.admitControl(f.ctx, f.remoteKey)
	if err != nil {
		f.result <- controlObserved{err: err}
		return
	}
	s := messaging.ControlSession{Frames: conn.MessageFrames(f.ctx), Store: admitted, Contact: f.remoteKey}
	result, err := s.Serve(f.ctx)
	f.result <- controlObserved{result: result, err: err}
}
