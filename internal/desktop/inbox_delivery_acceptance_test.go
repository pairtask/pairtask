package desktop

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A deterministic broker boundary exercises the actual Node inbox and
// forwarder, including failures after one conversation has been collected.
func inboxDeliveryNode(t *testing.T, answer func(protocol.Message) protocol.Message) *Node {
	t.Helper()
	client, broker := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer broker.Close()
		decoder, encoder := json.NewDecoder(broker), json.NewEncoder(broker)
		for {
			var request protocol.Message
			if decoder.Decode(&request) != nil {
				return
			}
			if encoder.Encode(answer(request)) != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		_ = client.Close()
		<-done
	})
	return &Node{cfg: Config{Dir: t.TempDir()}, fwd: &forwarder{conn: client, in: bufio.NewScanner(client)}}
}

type inboxDeliveryBroker struct {
	failSecond bool
	backlog    int64
	pagesAfter *atomic.Int64 // counts contact_after pages asked for, when set
	legacy     bool          // an older broker: ignores contact_after
}

func (b inboxDeliveryBroker) answer(request protocol.Message) protocol.Message {
	if request.Type == protocol.TypeOperatorPairing {
		return protocol.Message{Type: protocol.TypeOperatorPairingResult, PairingResult: &protocol.PairingSnapshot{
			Contacts: []protocol.PairingContactView{{IdentityKey: "contact-a", Name: "A"}, {IdentityKey: "contact-b", Name: "B"}}}}
	}
	if request.ContactOp == protocol.ContactOpSync {
		return protocol.Message{Type: protocol.TypeError, Detail: "offline fixture"}
	}
	if b.failSecond && request.ContactKey == "contact-b" {
		return protocol.Message{Type: protocol.TypeError, Detail: "injected second-workspace read failure"}
	}
	if request.ContactAfter != nil && !b.legacy {
		if b.pagesAfter != nil {
			b.pagesAfter.Add(1)
		}
		return protocol.Message{Type: protocol.TypeOperatorContactResult, ContactPage: b.pageAfter(*request.ContactAfter)}
	}
	return protocol.Message{Type: protocol.TypeOperatorContactResult, ContactPage: b.page(request.ContactBefore)}
}

// pageAfter is the oldest 50 above after, newest first, as the broker
// answers contact_after (#425).
func (b inboxDeliveryBroker) pageAfter(after int64) *protocol.ContactMessagePage {
	page := &protocol.ContactMessagePage{PagedAfter: &after}
	top := min(b.backlog, after+50)
	for cursor := top; cursor > after; cursor-- {
		page.Messages = append(page.Messages, protocol.ContactMessageView{
			ID: fmt.Sprintf("in-%d", cursor), Cursor: cursor, Direction: "in", Text: "incoming"})
	}
	page.More = top < b.backlog
	return page
}

func (b inboxDeliveryBroker) page(before int64) *protocol.ContactMessagePage {
	newest := b.backlog
	if before > 0 {
		newest = before - 1
	}
	page := &protocol.ContactMessagePage{}
	for cursor := newest; cursor > 0 && cursor > newest-50; cursor-- {
		page.Messages = append(page.Messages, protocol.ContactMessageView{
			ID: fmt.Sprintf("in-%d", cursor), Cursor: cursor, Direction: "in", Text: "incoming"})
	}
	page.More = newest > 50
	return page
}

func TestInboxDeliveryAcceptanceLaterWorkspaceFailureDoesNotConsumeEarlierMessages(t *testing.T) {
	broker := inboxDeliveryBroker{failSecond: true, backlog: 1}
	n := inboxDeliveryNode(t, broker.answer)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := n.inbox(ctx, InboxArgs{NewOnly: true, Consumer: "reader"}); err == nil {
		t.Fatal("fixture did not reach the later workspace failure")
	}
	// The failed call returned no messages. The next successful call must
	// still show the earlier workspace's message.
	rows, err := n.inbox(ctx, InboxArgs{From: "contact-a", NewOnly: true, Consumer: "reader"})
	incrementalOK(t, err)
	incrementalIDs(t, rows, "in-1")
}

func TestInboxDeliveryAcceptanceLargeBacklogStillStartsAtOldestUnseen(t *testing.T) {
	broker := inboxDeliveryBroker{backlog: 5051}
	n := inboxDeliveryNode(t, broker.answer)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rows, err := n.inbox(ctx, InboxArgs{From: "contact-a", NewOnly: true, Consumer: "reader", Limit: 1})
	incrementalOK(t, err)
	incrementalIDs(t, rows, "in-1")
	incrementalPageEnd(t, rows[0])
}

// An incremental read over a long backlog is one page (#425): it pages
// forward from its cursor instead of walking the history back to it.
func TestInboxDeliveryAcceptanceBacklogReadIsOnePage(t *testing.T) {
	pages := &atomic.Int64{}
	broker := inboxDeliveryBroker{backlog: 5051, pagesAfter: pages}
	n := inboxDeliveryNode(t, broker.answer)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rows, err := n.inbox(ctx, InboxArgs{From: "contact-a", After: 4000, Consumer: "reader", Limit: 2})
	incrementalOK(t, err)
	incrementalIDs(t, rows, "in-4001", "in-4002")
	if got := pages.Load(); got != 1 {
		t.Fatalf("read %d pages for one page of messages", got)
	}
}

// An older broker ignores contact_after and answers its newest page: the
// read notices no echo and scans back the safe way, skipping nothing.
func TestInboxDeliveryAcceptanceOlderBrokerStillReadsFromTheCursor(t *testing.T) {
	broker := inboxDeliveryBroker{backlog: 5051, legacy: true}
	n := inboxDeliveryNode(t, broker.answer)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rows, err := n.inbox(ctx, InboxArgs{From: "contact-a", After: 4000, Consumer: "reader", Limit: 2})
	incrementalOK(t, err)
	incrementalIDs(t, rows, "in-4001", "in-4002")
}

func TestInboxDeliveryAcceptanceWaitFindsIncomingInLargeBacklog(t *testing.T) {
	broker := inboxDeliveryBroker{backlog: 5051}
	n := inboxDeliveryNode(t, broker.answer)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	answer, err := n.waitInbox(ctx, WaitArgs{From: "contact-a", Consumer: "reader", TimeoutSeconds: 1})
	incrementalOK(t, err)
	if !answer.Ready {
		t.Fatal("wait missed already-present incoming messages")
	}
	rows, err := n.inbox(ctx, InboxArgs{From: "contact-a", After: 5050, Consumer: "reader"})
	incrementalOK(t, err)
	_, seen := incrementalPosition(t, rows[0])
	if seen != 0 {
		t.Fatalf("wait advanced seen to %d", seen)
	}
}
