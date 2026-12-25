package chat

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/pairtask/pairtask/internal/protocol"
)

const (
	lookSelDark  = "48;2;49;51;55"    // #313337
	lookSelLight = "48;2;234;234;230" // #EAEAE6
	lookGoldDark = "38;2;224;165;74"  // #E0A54A
)

// lookMachine is a confirmed machine whose rounds stand as sync says; nil
// for one whose broker reports no summary.
func lookMachine(name string, sync *protocol.ContactSyncView) protocol.PairingContactView {
	c := protocol.PairingContactView{IdentityKey: name, LocalName: name, Confirmed: true}
	if sync != nil {
		c.Summary = &protocol.PairingContactSummary{Sync: *sync}
	}
	return c
}

// lookModel has five connected machines, one whose rounds fail, four idle,
// one never seen and one unknown, and an agent here.
func lookModel(width int) *Model {
	m := reviewAgentsModel(width)
	m.baseline, m.conn = true, Connected
	m.statuses.byAgent["builder"] = protocol.AgentStatus{AgentID: "builder", State: "active", DeclaredAt: time.Now()}
	synced := time.Now()
	var contacts []protocol.PairingContactView
	add := func(n int, name string, sync *protocol.ContactSyncView) {
		for i := range n {
			contacts = append(contacts, lookMachine(fmt.Sprintf("%s-%d", name, i), sync))
		}
	}
	add(1, "unknown", nil)
	add(1, "unseen", &protocol.ContactSyncView{})
	add(4, "idle", &protocol.ContactSyncView{LastSuccess: &synced})
	add(1, "cut", &protocol.ContactSyncView{LastSuccess: &synced, Failures: 3})
	add(5, "live", &protocol.ContactSyncView{Live: true})
	m.pairing.snapshot = &protocol.PairingSnapshot{Contacts: contacts, ContactsTotal: len(contacts)}
	return m
}

func lastMachineRow(m *Model) string {
	rows := m.agentsPairedMachines()
	return rows[len(rows)-1]
}

func TestAgentsLookCountsOtherMachinesByState(t *testing.T) {
	row := lastMachineRow(lookModel(110))
	if got, want := ansi.Strip(row), "+2 more connected · 1 sync cut · 4 idle · 1 not seen · 1 unknown"; got != want {
		t.Errorf("machine counts are %q, want %q", got, want)
	}
	if strings.Count(row, lookGoldDark) != 1 || !strings.Contains(row, lookGoldDark+"m1 sync cut") {
		t.Errorf("only the sync-cut count is gold: %q", row)
	}
}

func TestAgentsLookLeavesOutZeroCounts(t *testing.T) {
	m := lookModel(110)
	m.pairing.snapshot.Contacts = m.pairing.snapshot.Contacts[2:4] // two idle ones
	if got := ansi.Strip(lastMachineRow(m)); got != "2 idle" {
		t.Errorf("machine counts are %q, want only the idle ones", got)
	}
}

func TestAgentsLookCutsTheCountsFromTheRight(t *testing.T) {
	m := lookModel(40)
	got := ansi.Strip(lastMachineRow(m))
	if !strings.HasPrefix(got, "+2 more connected") {
		t.Errorf("counts at 40 columns lost the first count: %q", got)
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("counts at 40 columns need an ellipsis: %q", got)
	}
	if ansi.StringWidth(got) > m.pairWidth() {
		t.Errorf("counts at 40 columns exceed %d cells: %q", m.pairWidth(), got)
	}
}

// The selected row follows the theme in both panels: a style copied when
// the package loads would keep the colours from before applyTheme.
func TestSelectedRowFollowsTheTheme(t *testing.T) {
	t.Cleanup(func() { applyTheme(darkPalette) })
	for _, look := range []struct {
		name string
		p    palette
		sel  string
	}{{"dark", darkPalette, lookSelDark}, {"light", lightPalette, lookSelLight}} {
		for name, rows := range map[string]func(*Model) []string{"agents": (*Model).agentsPanelRows, "pair": (*Model).pairPanelRows} {
			t.Run(look.name+"/"+name, func(t *testing.T) {
				m := lookModel(110) // a new chat starts dark
				applyTheme(look.p)
				checkOneSelectedRow(t, rows(m), look.sel)
			})
		}
	}
}

func checkOneSelectedRow(t *testing.T, rows []string, sel string) {
	t.Helper()
	var picked []string
	for _, row := range rows {
		if strings.Contains(row, sel) {
			picked = append(picked, row)
		}
	}
	if len(picked) != 1 {
		t.Fatalf("%d rows have the selected background %s:\n%s", len(picked), sel, strings.Join(rows, "\n"))
	}
	if ansi.StringWidth(picked[0]) != 100 {
		t.Errorf("the selected row is %d columns wide, want the panel's 100", ansi.StringWidth(picked[0]))
	}
}

// A blank line parts this machine's agents from the other machines, and
// there is none when no machine is paired.
func TestAgentsLookSeparatesTheOtherMachines(t *testing.T) {
	m := lookModel(110)
	here, gone := agentSections(m.agentLines())
	local := len(m.localPresenceRows(here, gone))
	rows := m.agentsPresenceSummary(here, gone)
	if rows[local] != "" {
		t.Errorf("no blank line before the machines: %q", rows)
	}
	m.pairing.snapshot = nil
	if alone := m.agentsPresenceSummary(here, gone); len(alone) != local {
		t.Errorf("rows after the agents here with no machine paired: %q", alone[local:])
	}
}
