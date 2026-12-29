//go:build linux

package server

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

const (
	guestClaimRoom  = "engineering"
	guestClaimRoot  = "room-claim-question"
	hostClaimAgent  = "host-worker"
	guestClaimAgent = "worker"
)

type guestClaimRoomFixture struct {
	host   *redeemOperatorFixture
	local  *sessionProbe
	guests []guestClaimVisitor
}

type guestClaimVisitor struct {
	host, guest instantSide
	worker      *sessionProbe
	link        *guestClaimLink
	parent      string
}

// guestClaimLink can disconnect a fixture without quitting either broker or
// changing the room or pairing. Only the guest has a dialable address.
type guestClaimLink struct {
	mu      sync.Mutex
	offline bool
	conn    net.Conn
}

func (l *guestClaimLink) dial(ctx context.Context, address string) (net.Conn, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.offline {
		return nil, errors.New("test guest offline")
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err == nil {
		l.conn = conn
	}
	return conn, err
}

func (l *guestClaimLink) setOffline(offline bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.offline = offline
	if offline && l.conn != nil {
		_ = l.conn.Close()
		l.conn = nil
	}
}

func openGuestClaimRoom(t *testing.T, visitors int) *guestClaimRoomFixture {
	t.Helper()
	cfg := redeemConfig()
	cfg.MessageTick = make(chan time.Time)
	host := newRedeemOperator(t, cfg, "")
	hostEP, err := host.h.PairingEndpoint()
	operatorNoError(t, err)
	address := relayToPairing(t, host)
	local, _ := roomPeer(host.operatorFixture, hostClaimAgent, protocol.Version, guestClaimRoom)
	f := &guestClaimRoomFixture{host: host, local: local}
	for i := range visitors {
		link := &guestClaimLink{}
		guestCfg := redeemConfig()
		guestCfg.MessageTick = make(chan time.Time)
		guestCfg.Dial = link.dial
		guest := newRedeemOperator(t, guestCfg, "")
		guestEP, err := guest.h.PairingEndpoint()
		operatorNoError(t, err)
		messageConfirm(host, guestEP.Identity, i+1)
		messageJoinedContact(guest, hostEP.Identity.Fingerprint(), address)
		v := guestClaimVisitor{
			host:   instantSide{host, guestEP.Identity.Fingerprint()},
			guest:  instantSide{guest, hostEP.Identity.Fingerprint()},
			worker: &sessionProbe{operatorPeer: guest.peer(guestClaimAgent, protocol.Version)},
			link:   link,
		}
		v.guest.shareRemoteAgents(t, guestClaimAgent)
		guest.h.SyncMessages(v.guest.key)
		awaitInstantExchange(t, v.guest, "guest did not connect")
		v.host.remoteRoomMember("add", guestClaimRoom, guestClaimAgent)
		f.guests = append(f.guests, v)
	}
	return f
}

func (f *guestClaimRoomFixture) post(t *testing.T) {
	t.Helper()
	got := signedRoomOperator(f.host.operatorFixture, roomOperatorMessage(guestClaimRoot, guestClaimRoom))
	operatorEqual(t, "host post accepted", got.text("stage"), "accepted")
	operatorEqual(t, "local agent receives the parent", nextMessage(f.local).MessageID, guestClaimRoot)
	for i := range f.guests {
		f.guests[i].takeCopy(t)
	}
}

// takeCopy reads the guest agent's copy of the host's post.
func (v *guestClaimVisitor) takeCopy(t *testing.T) {
	t.Helper()
	copy := nextMessage(v.worker)
	if copy.Remote == nil {
		t.Fatalf("guest got no copy: %+v", copy)
	}
	operatorEqual(t, "guest's parent", copy.Remote.Room+" "+copy.Remote.Contact, guestClaimRoom+" "+v.guest.key)
	v.parent = copy.MessageID
}

func (v guestClaimVisitor) claim(kind, task string) sessionWire {
	got, _ := v.worker.request(kind, map[string]any{
		"message_id": v.parent, "task": task, "role": protocol.RoleOwner,
	})
	return got
}

func (v guestClaimVisitor) read(t *testing.T) sessionWire {
	t.Helper()
	got, _ := v.worker.request(protocol.TypeClaimGet, map[string]any{"message_id": v.parent})
	operatorEqual(t, "guest reads its delivered parent", got.text("type"), protocol.TypeClaimResult)
	return got
}

func (f *guestClaimRoomFixture) change(kind, task, topic string) sessionWire {
	fields := map[string]any{"operator_message_id": guestClaimRoot, "task": task, "role": protocol.RoleOwner}
	if kind == protocol.TypeClaimSet {
		fields["topic"] = topic
	}
	got, _ := f.local.request(kind, fields)
	return got
}

func waitGuestClaimView(t *testing.T, read func() sessionWire, ready func(sessionWire) bool) sessionWire {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for {
		view := read()
		if ready(view) {
			return view
		}
		if time.Now().After(deadline) {
			t.Fatalf("guest did not receive expected claim state: %s", sessionJSON(view))
		}
		time.Sleep(10 * time.Millisecond)
	}
}
