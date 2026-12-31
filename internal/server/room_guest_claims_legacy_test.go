//go:build linux

package server

import (
	"context"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/peer/firstcontact"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/store"
)

// claimV24Store exposes the capabilities an older host had, while keeping
// the same durable store and normal protocol negotiation inside the fixture.
type claimV24Store struct{ *store.PeerMessages }

func (claimV24Store) KeepsRoomClaims() bool   { return false }
func (claimV24Store) ExchangesIdentity() bool { return false }

func openLegacyGuestClaimRoom(t *testing.T) *guestClaimRoomFixture {
	t.Helper()
	f := openGuestClaimRoom(t, 0)
	ep, err := f.host.h.PairingEndpoint()
	operatorNoError(t, err)
	cfg := redeemConfig()
	cfg.MessageTick = make(chan time.Time)
	address := listenClaimV24(t, f)
	guest := newRedeemOperator(t, cfg, "")
	guestEP, err := guest.h.PairingEndpoint()
	operatorNoError(t, err)
	messageConfirm(f.host, guestEP.Identity, 1)
	messageJoinedContact(guest, ep.Identity.Fingerprint(), address)
	v := guestClaimVisitor{
		host:   instantSide{f.host, guestEP.Identity.Fingerprint()},
		guest:  instantSide{guest, ep.Identity.Fingerprint()},
		worker: &sessionProbe{operatorPeer: guest.peer(guestClaimAgent, protocol.Version)},
	}
	v.guest.shareRemoteAgents(t, guestClaimAgent)
	v.guest.f.h.SyncMessages(v.guest.key)
	awaitInstantExchange(t, v.guest, "guest did not negotiate with the v24 host")
	v.host.remoteRoomMember("add", guestClaimRoom, guestClaimAgent)
	f.guests = append(f.guests, v)
	return f
}

func listenClaimV24(t *testing.T, f *guestClaimRoomFixture) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	operatorNoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		var active sync.WaitGroup
		defer close(done)
		defer active.Wait()
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			active.Add(1)
			go func() {
				defer active.Done()
				defer raw.Close()
				if err := serveClaimV24(ctx, f, raw); err != nil && ctx.Err() == nil {
					t.Logf("legacy message session: %v", err)
				}
			}()
		}
	}()
	t.Cleanup(func() {
		cancel()
		ln.Close()
		<-done
	})
	return ln.Addr().String()
}

func serveClaimV24(ctx context.Context, f *guestClaimRoomFixture, raw net.Conn) error {
	ep, err := f.host.h.PairingEndpoint()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	conn, err := firstcontact.ServerWith(ctx, raw, ep.Identity, ep.Clock, firstcontact.ServerOptions{MessagePins: ep.MessagePins})
	if err != nil {
		return err
	}
	defer conn.Close()
	contact := conn.Connection().PeerLeaf
	end, ok := ep.BeginMessages(contact)
	if !ok {
		return fmt.Errorf("legacy host is already exchanging messages with this guest")
	}
	moved := false
	defer func() { end(moved) }()
	admitted, err := ep.Admit(ctx, contact)
	if err != nil {
		return err
	}
	old, ok := admitted.(*store.PeerMessages)
	if !ok {
		return fmt.Errorf("fixture store lacks a v24 capability")
	}
	session := messaging.Session{Frames: conn.MessageFrames(ctx), Store: claimV24Store{old}, Contact: contact, Now: ep.Clock}
	result, version, err := session.OpenServe(ctx)
	moved = result.Moved()
	if err != nil {
		return err
	}
	if version != 24 {
		return fmt.Errorf("legacy host negotiated v%d, want v24", version)
	}
	_, err = session.AnswerLive(false)
	return err
}

func TestRoomGuestClaimsStayPendingWithAV24Host(t *testing.T) {
	f := openLegacyGuestClaimRoom(t)
	v := f.guests[0]
	var peerVersion int
	operatorNoError(t, v.guest.f.db.QueryRow(`SELECT peer_version FROM peer_contacts WHERE identity_key = ?`, v.guest.key).Scan(&peerVersion))
	operatorEqual(t, "guest negotiated the older host's version", peerVersion, 24)
	posted := signedRoomOperator(f.host.operatorFixture, roomOperatorMessage(guestClaimRoot, guestClaimRoom))
	operatorEqual(t, "v24 host post accepted", posted.text("stage"), "accepted")
	nextMessage(f.local)
	v.takeLegacyCopy(t)
	got := v.claim(protocol.TypeClaimSet, protocol.TaskReply)
	operatorEqual(t, "guest may claim on the v24 host's post", got.text("type"), protocol.TypeClaimResult)
	waitGuestClaimView(t, func() sessionWire {
		v.guest.f.h.SyncMessages(v.guest.key)
		return f.change(protocol.TypeClaimGet, protocol.TaskReply, "")
	}, func(view sessionWire) bool {
		_, found := guestClaimFor(t, view, guestClaimAgent, protocol.TaskReply)
		return found
	})
	claim, found := guestClaimFor(t, v.read(t), guestClaimAgent, protocol.TaskReply)
	operatorEqual(t, "guest still has its local claim", found, true)
	operatorEqual(t, "the v24 host's receipt does not confirm the claim to the guest", claim.Pending, true)
}

// The guest has no periodic message tick. Its first sync can still be
// finishing negotiation when the host posts. Drive sync until the guest
// receives the parent, then stop before testing the claim and its receipt.
func (v *guestClaimVisitor) takeLegacyCopy(t *testing.T) {
	t.Helper()
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		for {
			v.guest.f.h.SyncMessages(v.guest.key)
			select {
			case <-stop:
				return
			case <-tick.C:
			}
		}
	}()
	defer func() { close(stop); <-done }()
	v.takeCopy(t)
}
