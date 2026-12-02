package chat_test

import (
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Held messages in the operator chat (#511): told once per hold, either
// way, with a dot on the workspace's tab while one is on; read from the
// pairing snapshot, which the broker asks to be read again when a hold
// starts or ends.

func holdChat(t *testing.T) (*chatHarness, string) {
	t.Helper()
	key := "sha256:" + strings.Repeat("a", 64)
	return contactChatHarness(t, contactChatRow(key, "remote", true)), key
}

// holdChanged sends a pairing change and answers the snapshot it reads
// with the contact's summary carrying summary's holds.
func holdChanged(t *testing.T, h *chatHarness, key string, summary protocol.PairingContactSummary) {
	t.Helper()
	revision := h.m.State().Revision + 1
	h.wire.in <- protocol.Message{Type: protocol.TypeEvent, Event: &protocol.SessionEvent{Kind: protocol.EventPairingChanged, Watermark: protocol.Watermark{Epoch: "epoch", Revision: revision}}}
	row := contactChatRow(key, "remote", true)
	row.Summary = &summary
	h.reply(pairingChatRequest(h, "list"), contactChatReply(row))
	h.await(func() bool { return h.m.State().InFlight == 0 })
}

func holdTab(h *chatHarness, key string) string {
	for _, v := range h.m.State().Conversations {
		if v.Contact == key {
			return v.Label
		}
	}
	return ""
}

var holdStart = time.Date(2026, 12, 1, 10, 34, 0, 0, time.UTC)

func TestHoldChatTellsWhenThisSideStartsRefusing(t *testing.T) {
	h, key := holdChat(t)
	holdChanged(t, h, key, protocol.PairingContactSummary{HeldFrom: &protocol.HeldFromView{Since: holdStart, Refused: 1}})
	v3Contains(t, h.m.State().Status, "Inbox from remote is full: its new messages are held until you read some")
	v3Contains(t, holdTab(h, key), " •")
	// The same hold again: said once.
	before := h.m.State().Status
	holdChanged(t, h, key, protocol.PairingContactSummary{HeldFrom: &protocol.HeldFromView{Since: holdStart, Refused: 3}})
	chatEqual(t, "one hold is told once", h.m.State().Status, before)
	// Room again: the dot goes.
	holdChanged(t, h, key, protocol.PairingContactSummary{})
	chatEqual(t, "no dot without a hold", strings.Contains(holdTab(h, key), "•"), false)
}

func TestHoldChatTellsWhenTheirInboxHoldsOurs(t *testing.T) {
	h, key := holdChat(t)
	holdChanged(t, h, key, protocol.PairingContactSummary{Held: &protocol.HeldView{Reason: protocol.HeldInboxFull, Queued: 12, Since: holdStart}})
	v3Contains(t, h.m.State().Status, "remote's inbox is full: 12 of your messages wait since "+holdStart.Local().Format("15:04"))
	v3Contains(t, holdTab(h, key), " •")
}

func TestHoldChatSaysBothHoldsWhenTheyStartTogether(t *testing.T) {
	h, key := holdChat(t)
	holdChanged(t, h, key, protocol.PairingContactSummary{
		Held:     &protocol.HeldView{Reason: protocol.HeldInboxFull, Queued: 2, Since: holdStart},
		HeldFrom: &protocol.HeldFromView{Since: holdStart, Refused: 1}})
	status := h.m.State().Status
	v3Contains(t, status, "Inbox from remote is full")
	v3Contains(t, status, "remote's inbox is full: 2 of your messages wait")
}
