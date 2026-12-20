//go:build linux

package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/hub"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
)

type instantPair struct {
	inviter, joiner            *redeemOperatorFixture
	inviterKey, joinerKey      string
	forwardDials, reverseDials atomic.Int32
	mu                         sync.Mutex
	link                       net.Conn
}

func newInstantPair(t *testing.T) *instantPair {
	t.Helper()
	return newInstantPairSeeded(t, nil)
}

func newInstantPairSeeded(t *testing.T, seed func(*instantPair)) *instantPair {
	t.Helper()
	p := &instantPair{}
	inviterCfg := redeemConfig()
	inviterCfg.MessageTick = make(chan time.Time)
	inviterCfg.Dial = func(context.Context, string) (net.Conn, error) {
		p.reverseDials.Add(1)
		return nil, errors.New("no reverse address")
	}
	inviter := newRedeemOperator(t, inviterCfg, "")
	joinerCfg := redeemConfig()
	joinerCfg.MessageTick = make(chan time.Time)
	ready := make(chan struct{})
	dial := joinerCfg.Dial
	joinerCfg.Dial = func(ctx context.Context, destination string) (net.Conn, error) {
		select {
		case <-ready:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		p.forwardDials.Add(1)
		conn, err := dial(ctx, destination)
		if err == nil {
			p.mu.Lock()
			p.link = conn
			p.mu.Unlock()
		}
		return conn, err
	}
	joiner := newRedeemOperator(t, joinerCfg, "")
	inviterEP, err := inviter.h.PairingEndpoint()
	operatorNoError(t, err)
	joinerEP, err := joiner.h.PairingEndpoint()
	operatorNoError(t, err)
	inviterKey, joinerKey := inviterEP.Identity.Fingerprint(), joinerEP.Identity.Fingerprint()
	messageConfirm(inviter, joinerEP.Identity, 1)
	messageJoinedContact(joiner, inviterKey, relayToPairing(t, inviter))
	p.inviter, p.joiner, p.inviterKey, p.joinerKey = inviter, joiner, inviterKey, joinerKey
	if seed != nil {
		seed(p)
	}
	close(ready)
	joiner.h.SyncMessages(inviterKey)
	if seed == nil {
		awaitInstantExchange(t, instantSide{joiner, inviterKey}, "initial empty exchange did not complete")
	} else {
		p.awaitSeededExchange(t)
	}
	return p
}

// A seeded round stores up to SessionMessages in each direction before
// LastSuccess advances. Keep the three-second stall check, measuring
// progress only by newly stored messages, within one session's budget.
func (p *instantPair) awaitSeededExchange(t *testing.T) {
	t.Helper()
	progress := time.Now()
	deadline := progress.Add(hub.MessageBudget)
	received := 0
	for {
		status := p.joiner.h.MessageSyncStatus(p.inviterKey)
		if !status.LastSuccess.IsZero() {
			return
		}
		total := p.inviter.countInboundPeerMessages() + p.joiner.countInboundPeerMessages()
		if total > received {
			progress, received = time.Now(), total
		}
		if time.Since(progress) >= 3*time.Second || time.Now().After(deadline) {
			t.Fatalf("seeded exchange incomplete: received=%d idle=%s dials=%d last_failure=%q",
				received, time.Since(progress), p.forwardDials.Load(), status.LastFailure)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (p *instantPair) assertOneConnection(t *testing.T) {
	t.Helper()
	operatorEqual(t, "no reverse dial", p.reverseDials.Load(), int32(0))
	operatorEqual(t, "one forward dial", p.forwardDials.Load(), int32(1))
}

func (side instantSide) send(t *testing.T, id, text string) {
	t.Helper()
	response := side.f.signedSend(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpSend,
		ContactKey: side.key, MessageID: id, ContactText: text})
	operatorEqual(t, "send accepted", response.Type, protocol.TypeOperatorContactResult)
}

// An established connection must carry a later inviter send even though
// only the joiner knows a dialable address and no periodic sync tick fires.
func TestInstantTransportAcceptanceInviterSendsAfterIdleExchange(t *testing.T) {
	p := newInstantPair(t)
	(instantSide{p.inviter, p.joinerKey}).send(t, "after-idle", "send without waiting for a poll")
	awaitMessageDelivery(t, p.inviter.st.PeerMessages(), p.joinerKey, "after-idle")
	p.assertOneConnection(t)
	response := p.joiner.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpList, ContactKey: p.inviterKey})
	if response.ContactPage == nil || len(response.ContactPage.Messages) != 1 {
		t.Fatalf("recipient must see exactly one message: %+v", response)
	}
	operatorEqual(t, "exact text", response.ContactPage.Messages[0].Text, "send without waiting for a poll")
}

type instantSide struct {
	f   *redeemOperatorFixture
	key string
}

func (p *instantPair) sides() []instantSide {
	return []instantSide{{p.inviter, p.joinerKey}, {p.joiner, p.inviterKey}}
}

func (side instantSide) sendBatch(t *testing.T, count int, body string, done chan<- struct{}) {
	t.Helper()
	defer func() { done <- struct{}{} }()
	for n := 0; n < count; n++ {
		side.send(t, fmt.Sprintf("both-%d", n), body)
	}
}

func awaitInstantSends(t *testing.T, done <-chan struct{}) {
	t.Helper()
	for range 2 {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("concurrent sends blocked")
		}
	}
}

func (side instantSide) awaitBatch(t *testing.T, count int) {
	t.Helper()
	for n := 0; n < count; n++ {
		awaitMessageDelivery(t, side.f.st.PeerMessages(), side.key, fmt.Sprintf("both-%d", n))
	}
}

func (side instantSide) markFirstRead(t *testing.T) {
	t.Helper()
	response := side.f.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpRead,
		ContactKey: side.key, MessageID: "read-first", ContactRead: []string{"both-0"}})
	operatorEqual(t, "read accepted", response.Type, protocol.TypeOperatorContactResult)
	if response.ContactMarked == nil || *response.ContactMarked != 1 {
		t.Fatalf("read not marked: %+v", response)
	}
}

func instantReadStates(rows []messaging.Row) (read, confirmed bool) {
	for _, row := range rows {
		if row.ID != "both-0" {
			continue
		}
		switch row.Direction {
		case messaging.DirOut:
			read = row.State == messaging.StateRead
		case messaging.DirIn:
			confirmed = row.Receipt == messaging.ReceiptConfirmed
		}
	}
	return
}

func (side instantSide) awaitReadReceipt(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		rows, _, err := side.f.st.PeerMessages().Page(context.Background(), side.key, 0, 64)
		operatorNoError(t, err)
		read, confirmed := instantReadStates(rows)
		if read && confirmed {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("read receipt not propagated: read=%v confirmed=%v", read, confirmed)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestInstantTransportAcceptanceBothDirectionsAndReadReceipts(t *testing.T) {
	p := newInstantPair(t)
	// More than one session batch; identical IDs on opposite sides are valid.
	const count = messaging.SessionMessages + 1
	sides := p.sides()
	done := make(chan struct{}, 2)
	go sides[0].sendBatch(t, count, "from inviter", done)
	go sides[1].sendBatch(t, count, "from joiner", done)
	awaitInstantSends(t, done)
	for _, side := range sides {
		side.awaitBatch(t, count)
	}
	// Observe both outboxes BEFORE reading either inbox; receipts can overtake
	// a later delivery-state observation on a live link.
	for _, side := range sides {
		side.markFirstRead(t)
	}
	for _, side := range sides {
		side.awaitReadReceipt(t)
	}
	p.assertOneConnection(t)
}

// Dropping a healthy transport cannot discard queued work or require a
// periodic sync tick to recover. The receiver sees the stable message once.
func TestInstantTransportAcceptanceReconnectWithoutPeriodicTick(t *testing.T) {
	p := newInstantPair(t)
	(instantSide{p.inviter, p.joinerKey}).send(t, "before-drop", "before disconnect")
	awaitMessageDelivery(t, p.inviter.st.PeerMessages(), p.joinerKey, "before-drop")
	p.mu.Lock()
	link := p.link
	p.mu.Unlock()
	if link == nil {
		t.Fatal("no live transport")
	}
	operatorNoError(t, link.Close())
	(instantSide{p.inviter, p.joinerKey}).send(t, "after-drop", "after disconnect")
	awaitMessageDelivery(t, p.inviter.st.PeerMessages(), p.joinerKey, "after-drop")
	response := p.joiner.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpList, ContactKey: p.inviterKey})
	if response.ContactPage == nil || len(response.ContactPage.Messages) != 2 {
		t.Fatalf("reconnect lost or duplicated rows: %+v", response)
	}
	operatorEqual(t, "inviter never dials", p.reverseDials.Load(), int32(0))
	if p.forwardDials.Load() < 2 {
		t.Fatal("disconnected transport never replaced")
	}
}

// Idle contacts must not consume the four short-session worker slots and
// prevent the fifth contact from establishing a usable live connection.
func awaitInstantExchange(t *testing.T, side instantSide, failure string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for side.f.h.MessageSyncStatus(side.key).LastSuccess.IsZero() {
		if time.Now().After(deadline) {
			t.Fatal(failure)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func instantIdleContacts(t *testing.T, inviter *redeemOperatorFixture, key, route string) []instantSide {
	t.Helper()
	contacts := make([]instantSide, 0, 5)
	for n := 0; n < 5; n++ {
		cfg := redeemConfig()
		cfg.MessageTick = make(chan time.Time)
		joiner := newRedeemOperator(t, cfg, "")
		joined, err := joiner.h.PairingEndpoint()
		operatorNoError(t, err)
		messageConfirm(inviter, joined.Identity, n+1)
		messageJoinedContact(joiner, key, route)
		joiner.h.SyncMessages(key)
		awaitInstantExchange(t, instantSide{joiner, key}, fmt.Sprintf("contact %d starved by earlier idle contacts", n+1))
		contacts = append(contacts, instantSide{joiner, joined.Identity.Fingerprint()})
	}
	return contacts
}

func assertInstantContactMessage(t *testing.T, side instantSide, id string) {
	t.Helper()
	response := side.f.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpList, ContactKey: side.key})
	if response.ContactPage == nil || len(response.ContactPage.Messages) != 1 {
		t.Fatalf("contact did not receive its own message: %+v", response)
	}
	operatorEqual(t, "correct contact's message", response.ContactPage.Messages[0].ID, id)
}

func TestInstantTransportAcceptanceFifthContactNotStarved(t *testing.T) {
	cfg := redeemConfig()
	cfg.MessageTick = make(chan time.Time)
	inviter := newRedeemOperator(t, cfg, "")
	ep, err := inviter.h.PairingEndpoint()
	operatorNoError(t, err)
	key := ep.Identity.Fingerprint()
	contacts := instantIdleContacts(t, inviter, key, relayToPairing(t, inviter))
	// All five connections are idle before any message is sent.
	for n, c := range contacts {
		id := fmt.Sprintf("fair-%d", n)
		(instantSide{inviter, c.key}).send(t, id, "all contacts remain reachable")
		awaitMessageDelivery(t, inviter.st.PeerMessages(), c.key, id)
		assertInstantContactMessage(t, instantSide{c.f, key}, id)
	}
}

func TestInstantTransportAcceptanceRotatesBeforeRelayByteLimit(t *testing.T) {
	for _, direction := range []string{"inviter", "joiner"} {
		t.Run(direction, func(t *testing.T) {
			p := newInstantPair(t)
			sender, recipient, key, source := p.inviter, p.joiner, p.joinerKey, p.inviterKey
			if direction == "joiner" {
				sender, recipient, key, source = p.joiner, p.inviter, p.inviterKey, p.joinerKey
			}
			text := strings.Repeat("x", messaging.TextBytes)
			const count = 30 // 480 KiB of text crosses the agreed 384 KiB rotation threshold.
			for n := 0; n < count; n++ {
				id := fmt.Sprintf("rotate-%d", n)
				(instantSide{sender, key}).send(t, id, text)
				awaitMessageDelivery(t, sender.st.PeerMessages(), key, id)
			}
			rows, _, err := recipient.st.PeerMessages().Page(context.Background(), source, 0, 64)
			operatorNoError(t, err)
			operatorEqual(t, "no lost or duplicated rotation messages", len(rows), count)
			for _, row := range rows {
				operatorEqual(t, "full payload survives rotation", row.Text, text)
			}
			if p.forwardDials.Load() < 2 {
				t.Fatal("link exceeded rotation threshold without replacing transport")
			}
			operatorEqual(t, "rotation retains dial ownership", p.reverseDials.Load(), int32(0))
		})
	}
}

func TestInstantTransportAcceptanceConfirmedPinLossStopsDelivery(t *testing.T) {
	p := newInstantPair(t)
	// There is no public revoke operation yet. Remove the confirmed contact
	// as a fault injection, then prove an already established TLS link does
	// not retain admission that the authoritative store has withdrawn.
	_, err := p.inviter.db.Exec("DELETE FROM peer_contacts WHERE identity_key = ?", p.joinerKey)
	operatorNoError(t, err)
	(instantSide{p.joiner, p.inviterKey}).send(t, "after-pin-loss", "must not arrive")
	deadline := time.Now().Add(3 * time.Second)
	for p.joiner.h.MessageSyncStatus(p.inviterKey).LastFailure == "" {
		if time.Now().After(deadline) {
			t.Fatal("link did not report loss of confirmed contact")
		}
		time.Sleep(5 * time.Millisecond)
	}
	operatorEqual(t, "no inbound message after pin loss", p.inviter.count("peer_messages"), 0)
	response := p.joiner.send(protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpList, ContactKey: p.inviterKey})
	if response.ContactPage == nil || len(response.ContactPage.Messages) != 1 {
		t.Fatalf("sender lost queued message: %+v", response)
	}
	if response.ContactPage.Messages[0].State == messaging.StateDelivered || response.ContactPage.Messages[0].State == messaging.StateRead {
		t.Fatalf("unadmitted message reported delivered: %+v", response.ContactPage.Messages[0])
	}
}

func TestInstantTransportAcceptancePrequeuedBacklogDrainsWithoutAnotherWake(t *testing.T) {
	const count = messaging.SessionMessages + 1
	p := newInstantPairSeeded(t, func(p *instantPair) {
		for _, side := range []struct {
			f   *redeemOperatorFixture
			key string
		}{{p.inviter, p.joinerKey}, {p.joiner, p.inviterKey}} {
			for n := 0; n < count; n++ {
				_, err := side.f.st.PeerMessages().Queue(context.Background(), signedQueuedContact(side.f, side.key, fmt.Sprintf("backlog-%d", n), "queued before connection"))
				operatorNoError(t, err)
			}
		}
	})
	for _, side := range []struct {
		f   *redeemOperatorFixture
		key string
	}{{p.inviter, p.joinerKey}, {p.joiner, p.inviterKey}} {
		awaitMessageDelivery(t, side.f.st.PeerMessages(), side.key, fmt.Sprintf("backlog-%d", count-1))
	}
	p.assertOneConnection(t)
}
