package chat_test

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func TestPairWrappedConfirmationReview(t *testing.T) {
	for _, width := range []int{120, 200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			h := wrappedPairScreen(t, width)
			assertPairOverview(t, ansi.Strip(h.m.View().Content), width)
			// Skip the eleven sync failures to reach the re-paired machine.
			for range 11 {
				h.input(chatKey(tea.KeyDown, 0))
			}
			h.input(tea.KeyPressMsg{Code: 's', Text: "s"})
			shown := ansi.Strip(h.m.View().Content)
			if !strings.Contains(shown, "y share") || !strings.Contains(shown, "with work-mac?") {
				t.Errorf("confirmation clipped %s", shown)
			}
		})
	}
}

func wrappedPairScreen(t *testing.T, width int) *chatHarness {
	t.Helper()
	h := pairingChatHarness(t, true)
	h.input(tea.WindowSizeMsg{Width: width, Height: 24})
	v2Command(h, "/pair status")
	req := pairingChatRequest(h, "status")
	result := contactChatReply(wrappedPairContacts()...)
	result.PairingResult.SelfIdentity = "sha256:" + strings.Repeat("a", 64)
	result.PairingResult.SelfName = "home"
	h.reply(req, result)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	return h
}

func wrappedPairContacts() []protocol.PairingContactView {
	var contacts []protocol.PairingContactView
	for i, name := range []string{"work-mac", "Studio Mac", "laptop", "library", "office", "desktop"} {
		c := contactChatRow(fmt.Sprintf("sha256:%064x", i+1), name, true)
		c.Summary = &protocol.PairingContactSummary{Sync: protocol.ContactSyncView{Live: true}}
		c.Destination = "private.example:7445"
		c.Dials = true
		if i == 0 {
			c.SharedBefore = []string{"worker-01", "worker-02", "worker-03", "worker-04", "worker-05", "worker-06", "worker-07", "worker-08", "worker-09", "worker-10", "worker-11", "worker-12"}
		}
		if i == 1 {
			c.Summary.Sync = protocol.ContactSyncView{LastFailure: "closed", Failures: 13}
		}
		if i == 2 {
			c.Summary.Sync = protocol.ContactSyncView{}
		}
		contacts = append(contacts, c)
	}
	for i := 6; i < 16; i++ {
		c := contactChatRow(fmt.Sprintf("sha256:%064x", i+1), fmt.Sprintf("studio-%02d", i), true)
		c.Summary = &protocol.PairingContactSummary{Sync: protocol.ContactSyncView{LastFailure: "closed", Failures: 13}}
		contacts = append(contacts, c)
	}
	return contacts
}

func assertPairOverview(t *testing.T, plain string, width int) {
	t.Helper()
	for _, line := range strings.Split(plain, "\n") {
		if ansi.StringWidth(line) > width {
			t.Errorf("overflow %q", line)
		}
	}
	if strings.Contains(plain, "private.example") || strings.Contains(plain, "sha256:") {
		t.Error("private details in overview")
	}
	if !strings.Contains(plain, "/pair check in its ⇄ tab") {
		t.Error("missing action for failing peer")
	}
}
