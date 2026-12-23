package chat

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func reviewPairModel(width int) *Model {
	m := hostedModel()
	m.width, m.height = width, 24
	m.panel = &panel{kind: panelPairing}
	s := m.pairing.snapshot
	s.Contacts = s.Contacts[:1]
	s.ContactsTotal = 1
	s.Contacts[0].SharedBefore = []string{"worker"}
	s.Contacts[0].Summary = &protocol.PairingContactSummary{Sync: protocol.ContactSyncView{Live: true}}
	return m
}

func pairReviewKey(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }

func TestPairReviewStaleConfirm(t *testing.T) {
	for _, what := range []string{"agents", "pairing", "page"} {
		t.Run(what, func(t *testing.T) {
			m := reviewPairModel(120)
			m.key(pairReviewKey('s'))
			if !strings.Contains(ansi.Strip(strings.Join(m.panelRows(17), "\n")), "y share") {
				t.Fatal("no confirmation")
			}
			next := *m.pairing.snapshot
			next.Contacts = slices.Clone(next.Contacts)
			c := &next.Contacts[0]
			switch what {
			case "agents":
				c.SharedBefore = append(c.SharedBefore, "new-agent")
			case "pairing":
				c.PairingEpoch++
			case "page":
				m.key(tea.KeyPressMsg{Code: tea.KeyPgDown})
			}
			if what != "page" {
				m.quietPairingResult(pendingRequest{}, protocol.Message{Type: protocol.TypeOperatorPairingResult, PairingResult: &next})
			}
			m.key(pairReviewKey('y'))
			if m.requested(kindContactShare, homeKey) {
				t.Fatal("share requested after change", what, m.status)
			}
		})
	}
}

func TestPairReviewVisibleSelection(t *testing.T) {
	for _, w := range []int{120, 200} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			m := reviewPairModel(w)
			s := m.pairing.snapshot
			for i := 1; i <= 10; i++ {
				s.Contacts = append(s.Contacts, protocol.PairingContactView{Confirmed: true, LocalName: fmt.Sprintf("peer-%02d", i), IdentityKey: fmt.Sprintf("sha256:%064x", i), Summary: &protocol.PairingContactSummary{Sync: protocol.ContactSyncView{LastFailure: "closed", Failures: 13}}})
			}
			s.ContactsTotal = len(s.Contacts)
			m.panelRows(m.layout().transcript)
			for range 10 {
				m.key(tea.KeyPressMsg{Code: tea.KeyDown})
				m.panelRows(m.layout().transcript)
			}
			m.key(pairReviewKey('s'))
			rows := ansi.Strip(strings.Join(m.panelRows(m.layout().transcript), "\n"))
			if !strings.Contains(rows, "y share") {
				t.Fatalf("confirmation not visible at %d columns: %s", w, rows)
			}
		})
	}
}

func TestPairReviewShareRequiresYes(t *testing.T) {
	for _, r := range []rune{'y', 'n'} {
		m := reviewPairModel(120)
		m.key(pairReviewKey('s'))
		if m.requested(kindContactShare, homeKey) {
			t.Fatal("shared before confirmation")
		}
		m.panelRows(17)
		m.key(pairReviewKey(r))
		if m.requested(kindContactShare, homeKey) != (r == 'y') {
			t.Fatalf("incorrect share after %c", r)
		}
	}
}
