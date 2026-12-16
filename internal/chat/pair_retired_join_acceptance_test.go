package chat_test

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestPairStatusRetiredJoinStaysInHistory(t *testing.T) {
	h := pairingChatHarness(t, true)
	h.input(tea.WindowSizeMsg{Width: 180, Height: 70})
	at := time.Now()
	snapshot := &protocol.PairingSnapshot{Joins: []protocol.PairingJoinView{
		{OperationID: "live-request", State: "awaiting_acceptance", CreatedAt: at, UpdatedAt: at},
		{OperationID: "old-retired", State: "awaiting_acceptance", CreatedAt: at, UpdatedAt: at, RetiredAt: &at},
		{OperationID: "old-unverified", State: "unverified", CreatedAt: at, UpdatedAt: at},
		{OperationID: "old-address-update", State: "address_moved", CreatedAt: at, UpdatedAt: at},
	}, JoinsTotal: 4}
	v2Command(h, "/pair status")
	req := pairingChatRequest(h, "status")
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorPairingResult, PairingResult: snapshot})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(chatKey('h', 0)) // the history shows on h (#673)
	view := ansi.Strip(h.m.View().Content)
	history := strings.Index(view, "History")
	if history < 0 {
		t.Fatalf("no history: %s", view)
	}
	v3Contains(t, view[:history], "live-request")
	for _, name := range []string{"old-retired", "old-unverified", "old-address-update"} {
		if strings.Contains(view[:history], name) || !strings.Contains(view[history:], name) {
			t.Fatalf("%s not in history only: %s", name, view)
		}
	}
	v3Contains(t, view[history:], "retired · history kept")
}
