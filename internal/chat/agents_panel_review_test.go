package chat

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func reviewAgentsModel(width int) *Model {
	m := New(Options{})
	m.width, m.height = width, 24
	m.panel = &panel{kind: panelAgents}
	m.statuses.byAgent = map[string]protocol.AgentStatus{}
	return m
}

func TestAgentsReviewCursor(t *testing.T) {
	for _, width := range []int{120, 200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m := reviewAgentsModel(width)
			for i := range 32 {
				id := fmt.Sprintf("agent-%02d", i)
				m.statuses.byAgent[id] = protocol.AgentStatus{AgentID: id, State: "active", DeclaredAt: time.Now(), Step: "selected-" + id}
			}
			m.panelRows(17)
			for range 31 {
				m.key(tea.KeyPressMsg{Code: tea.KeyDown})
				m.panelRows(17)
			}
			if id := m.selectedAgent(); id != "agent-31" {
				t.Fatalf("selected %q", id)
			}
			rows := ansi.Strip(strings.Join(m.panelRows(17), "\n"))
			if !strings.Contains(rows, "selected-agent-31") {
				t.Errorf("cursor and details left viewport: %s", rows)
			}
		})
	}
}

func TestAgentsReviewMidnight(t *testing.T) {
	midnight := time.Date(2026, 12, 16, 0, 0, 0, 0, time.Local)
	if !doneSince(protocol.Claim{State: protocol.ClaimDone, FinishedAt: &midnight}, midnight) {
		t.Error("a claim finished exactly at midnight belongs to the new day")
	}
}

func TestAgentsReviewReleasedOnly(t *testing.T) {
	m := reviewAgentsModel(120)
	m.claims.byMessage = map[string]protocol.ClaimPage{"msg": {
		Claims:         []protocol.Claim{{AgentID: "released-owner", State: protocol.ClaimReleased}},
		AssignmentPage: &protocol.AssignmentPage{Assignments: []protocol.Assignment{{AgentID: "released-reply", State: protocol.AssignmentReleased}}},
	}}
	for _, a := range m.agentLines() {
		t.Errorf("%s listed only because of a released role", a.id)
	}
}

func TestAgentsReviewForgottenDeclaration(t *testing.T) {
	m := reviewAgentsModel(120)
	st := protocol.AgentStatus{AgentID: "agent", State: "waiting", WaitingOn: "operator", DeclaredAt: time.Now().Add(-3 * time.Hour)}
	m.statuses.byAgent[st.AgentID] = st
	m.forgetAgent("@agent")
	if len(m.agentLines()) != 0 {
		t.Fatal("old declaration still listed")
	}
	st.DeclaredAt = time.Now()
	m.statuses.byAgent[st.AgentID] = st
	if len(m.agentLines()) != 1 {
		t.Error("new declaration still hidden")
	}
	st.Activity = &protocol.Activity{At: time.Now()}
	st.DeclaredAt = time.Now().Add(-3 * time.Hour)
	if (agentLine{st: &st}).gone() {
		t.Error("ignored recent activity")
	}
}

func TestAgentsReviewSummarizesPresenceAboveStatusRows(t *testing.T) {
	m := reviewAgentsModel(120)
	m.baseline, m.conn = true, Connected
	m.agents.list = []protocol.AgentPresence{{AgentID: "present"}}
	m.statuses.byAgent["away"] = protocol.AgentStatus{AgentID: "away", DeclaredAt: time.Now()}
	m.statuses.byAgent["old"] = protocol.AgentStatus{AgentID: "old", DeclaredAt: time.Now().Add(-3 * time.Hour)}

	panel := ansi.Strip(strings.Join(m.agentsPanelRows(), "\n"))
	summary, _, _ := strings.Cut(panel, "ON THIS MACHINE")
	for _, text := range []string{"1 online", "present", "1 offline here", "away", "1 not seen"} {
		if !strings.Contains(summary, text) {
			t.Errorf("summary is missing %q in %q", text, summary)
		}
	}
}

func TestAgentsReviewPartialPresenceKeepsUnlistedAgentsUnknown(t *testing.T) {
	m := reviewAgentsModel(120)
	m.baseline, m.conn = true, Connected
	m.agents.list = []protocol.AgentPresence{{AgentID: "present"}}
	m.agents.total, m.agents.partial = 2, true
	m.statuses.byAgent["unlisted"] = protocol.AgentStatus{AgentID: "unlisted", DeclaredAt: time.Now()}

	panel := ansi.Strip(strings.Join(m.agentsPanelRows(), "\n"))
	summary, _, _ := strings.Cut(panel, "ON THIS MACHINE")
	if !strings.Contains(summary, "partial presence list") {
		t.Errorf("summary does not explain partial presence in %q", summary)
	}
	if strings.Contains(summary, "offline here") || strings.Contains(summary, "unlisted") {
		t.Errorf("summary treated incomplete presence as offline in %q", summary)
	}
}

func TestAgentsReviewNamesSharedAgentsWithTheirMachine(t *testing.T) {
	m := reviewAgentsModel(120)
	m.baseline, m.conn = true, Connected
	m.pairing.snapshot = &protocol.PairingSnapshot{Contacts: []protocol.PairingContactView{{
		IdentityKey: homeKey, LocalName: "home-mac", Confirmed: true,
		Summary: &protocol.PairingContactSummary{Sync: protocol.ContactSyncView{Live: true}},
	}}}
	m.contacts.thread(homeKey).directory = []string{"claude-code", "claude-desktop"}
	m.claims.byMessage = map[string]protocol.ClaimPage{"msg": {
		Claims: []protocol.Claim{{AgentID: "claude-code", State: protocol.ClaimActive, Remote: &protocol.ClaimRemote{Workspace: homeKey}}},
	}}

	panel := ansi.Strip(strings.Join(m.agentsPanelRows(), "\n"))
	if !strings.Contains(panel, "home-mac  connected · shared claude-code, claude-desktop") {
		t.Errorf("missing the machine and its shared agents: %s", panel)
	}
	for _, a := range m.agentLines() {
		t.Errorf("remote claimant %q was counted as local", a.id)
	}
}

func TestAgentsReviewCapsConnectedMachineRows(t *testing.T) {
	m := reviewAgentsModel(120)
	m.pairing.snapshot = &protocol.PairingSnapshot{}
	for i := range 5 {
		name := fmt.Sprintf("machine-%d", i)
		m.pairing.snapshot.Contacts = append(m.pairing.snapshot.Contacts, protocol.PairingContactView{
			IdentityKey: name, LocalName: name, Confirmed: true,
			Summary: &protocol.PairingContactSummary{Sync: protocol.ContactSyncView{Live: true}},
		})
	}
	m.pairing.snapshot.Contacts = append(m.pairing.snapshot.Contacts, protocol.PairingContactView{
		IdentityKey: homeKey, LocalName: "home", Confirmed: true,
	})

	rows := m.agentsPairedMachines()
	if len(rows) != 4 {
		t.Fatalf("want three machines and one count row, got %q", rows)
	}
	summary := ansi.Strip(rows[3])
	if summary != "+2 more connected · 1 without a confirmed live connection" {
		t.Errorf("incorrect remaining machine counts: %q", summary)
	}
}
