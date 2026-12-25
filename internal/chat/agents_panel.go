package chat

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/status"
)

// The /agents screen (#673): who waits on you, one row per agent on this
// machine with what it is doing, and the ones not seen for two hours. Each
// connected agent shows its step. The selected agent shows the full details.

const (
	agentNameAt  = 3                           // after the dot
	agentStateAt = 21                          // after the name
	agentDoingAt = 32                          // after the state
	agentDetail  = agentDoingAt - agentStateAt // details' text under "doing"
)

// agentLine is one agent: connected now or not, its protocol, and its last
// declared status when one is loaded.
type agentLine struct {
	id      string
	online  bool
	version int
	st      *protocol.AgentStatus
}

// waitsOnYou: its status says it waits on the operator.
func (a agentLine) waitsOnYou() bool {
	return a.st != nil && a.st.WaitingOn == "operator" && (a.st.State == "waiting" || a.st.State == "blocked")
}

// lastSeen is the newest sign of the agent: its activity or its declaration.
func (a agentLine) lastSeen() time.Time {
	if a.st == nil {
		return time.Time{}
	}
	if a.st.Activity != nil && a.st.Activity.At.After(a.st.DeclaredAt) {
		return a.st.Activity.At
	}
	return a.st.DeclaredAt
}

// gone: not connected, from an old session, and silent for over two hours.
func (a agentLine) gone() bool {
	return !a.online && a.st != nil && !a.st.Connected && time.Since(a.lastSeen()) > protocol.StatusStaleAfter
}

// agentLines is every agent known here: online, with a status, holding a
// claim or seen in a conversation; online first, then by name.
func (m *Model) agentLines() []agentLine {
	byID := map[string]*agentLine{}
	get := func(id string) *agentLine {
		if byID[id] == nil {
			byID[id] = &agentLine{id: id}
		}
		return byID[id]
	}
	for _, a := range m.agents.list {
		l := get(a.AgentID)
		l.online, l.version = true, a.ProtocolVersion
	}
	for id, st := range m.statuses.byAgent {
		get(id).st = &st
	}
	for _, id := range append(m.localAgentHistory(), m.claimHolders()...) {
		get(id)
	}
	lines := make([]agentLine, 0, len(byID))
	for _, l := range byID {
		if !m.forgottenAgent(*l) {
			lines = append(lines, *l)
		}
	}
	sort.Slice(lines, func(i, j int) bool {
		if lines[i].online != lines[j].online {
			return lines[i].online
		}
		return lines[i].id < lines[j].id
	})
	return lines
}

// localAgentHistory counts local participants without treating remote
// senders as agents on this broker.
func (m *Model) localAgentHistory() []string {
	var ids []string
	for _, e := range m.timeline.order {
		if cameFrom(e.msg) == nil {
			ids = append(ids, e.msg.From)
		}
		ids = append(ids, e.msg.To)
		ids = append(ids, e.msg.Group...)
	}
	return pickable(ids, "", nil)
}

// claimHolders is every local agent holding a claim or an assignment.
func (m *Model) claimHolders() []string {
	var ids []string
	for _, page := range m.claims.byMessage {
		for _, c := range page.Claims {
			if c.Remote == nil && c.State != protocol.ClaimReleased {
				ids = append(ids, c.AgentID)
			}
		}
		ids = append(ids, assignees(page)...)
	}
	return ids
}

func assignees(page protocol.ClaimPage) []string {
	if page.AssignmentPage == nil {
		return nil
	}
	ids := make([]string, 0, len(page.Assignments))
	for _, a := range page.Assignments {
		if a.State != protocol.AssignmentReleased {
			ids = append(ids, a.AgentID)
		}
	}
	return ids
}

// agentSections splits the agents into those here and those gone, in the
// order the cursor walks them.
func agentSections(lines []agentLine) (here, gone []agentLine) {
	for _, a := range lines {
		if a.gone() {
			gone = append(gone, a)
		} else {
			here = append(here, a)
		}
	}
	return here, gone
}

func (m *Model) agentsPanelRows() []string {
	lines := m.agentLines()
	here, gone := agentSections(lines)
	m.panel.focus = [2]int{} // set again by the section holding the selected agent
	rows := append([]string{m.agentsTitle()}, m.agentsPresenceSummary(here, gone)...)
	rows = append(rows, "")
	rows = append(rows, m.waitingRows(here)...) // one not seen for 2h waits on nobody now
	rows = m.appendFocused(rows, m.hereRows(here), m.panel.selected < len(here))
	rows = m.appendFocused(rows, m.goneRows(gone, len(here)), m.panel.selected >= len(here))
	return append(rows, m.agentsNotes(lines)...)
}

// appendFocused appends a section; when it holds the selected agent, its
// focus, counted within the section, is moved to count within rows.
func (m *Model) appendFocused(rows, section []string, focused bool) []string {
	if focused {
		m.panel.focus[0] += len(rows)
		m.panel.focus[1] += len(rows)
	}
	return append(rows, section...)
}

func (m *Model) agentsTitle() string {
	return rightAligned(titleStyle.Render("Agents"), mutedStyle.Render("Esc closes · ⏎ details"), m.pairWidth())
}

// agentsPresenceSummary names the agents connected here and the known
// agents without a current connection here.
func (m *Model) agentsPresenceSummary(here, gone []agentLine) []string {
	if m.conn != Connected || !m.baseline {
		return []string{mutedStyle.Render("Agent presence unavailable")}
	}
	rows := m.localPresenceRows(here, gone)
	if machines := m.agentsPairedMachines(); len(machines) > 0 {
		rows = append(append(rows, ""), machines...) // a gap between the agents here and the other machines
	}
	return rows
}

func (m *Model) localPresenceRows(here, gone []agentLine) []string {
	var online, offline []string
	for _, a := range here {
		if a.online {
			online = append(online, a.id)
		} else {
			offline = append(offline, a.id)
		}
	}
	onlineLabel := fmt.Sprintf("%d online here", len(online))
	offlineRow := titleStyle.Render(fmt.Sprintf("%d offline here", len(offline))) + "  " + safe(strings.Join(offline, ", "))
	if m.agents.partial {
		onlineLabel += " shown"
		offlineRow = mutedStyle.Render("Offline status unavailable (partial presence list)")
	}
	onlineRow := titleStyle.Render(onlineLabel) + "  " + safe(strings.Join(online, ", "))
	rows := []string{
		ansi.Truncate(onlineRow, m.pairWidth(), "…"),
		ansi.Truncate(offlineRow, m.pairWidth(), "…"),
	}
	if len(gone) > 0 && !m.agents.partial {
		rows = append(rows, mutedStyle.Render(fmt.Sprintf("%d not seen for 2h+", len(gone))))
	}
	return rows
}

// Keep room for local status even when a workspace has many paired machines.
const pairedMachinesInAgentSummary = 3

// agentsPairedMachines shows a few connected machines with their shared
// names. The connection describes the machine, not any individual agent.
func (m *Model) agentsPairedMachines() []string {
	var rows []string
	others := map[string]int{}
	for _, contact := range m.contactsNow() {
		if !contact.Confirmed || unpairedHere(contact) {
			continue
		}
		state := stateOf(contact)
		if state.word == wordConnected && len(rows) < pairedMachinesInAgentSummary {
			rows = append(rows, m.agentPairedMachineRow(contact, state))
			continue
		}
		others[state.word]++
	}
	if line := otherMachines(others); line != "" {
		rows = append(rows, ansi.Truncate(line, m.pairWidth(), "…"))
	}
	return rows
}

func (m *Model) agentPairedMachineRow(contact protocol.PairingContactView, state machineState) string {
	row := titleStyle.Render(safe(navMachineName(contact))) + "  " + state.style.Render(state.word)
	if thread := m.contacts.threads[contact.IdentityKey]; thread != nil && len(thread.directory) > 0 {
		row += " · shared " + safe(strings.Join(thread.directory, ", "))
	}
	return ansi.Truncate(row, m.pairWidth(), "…")
}

// otherMachines counts the machines without a row of their own by /pair's
// word for each state, on one line; empty when there are none. Only "sync
// cut" is gold: an idle machine synced fine and needs nobody.
func otherMachines(counts map[string]int) string {
	var parts []string
	for _, word := range []string{wordConnected, wordSyncCut, wordIdle, wordNotSeen, wordUnknown} {
		n := counts[word]
		switch {
		case n == 0:
		case word == wordConnected:
			parts = append(parts, mutedStyle.Render(fmt.Sprintf("+%d more connected", n)))
		case word == wordSyncCut:
			parts = append(parts, queueStyle.Render(fmt.Sprintf("%d %s", n, word)))
		default:
			parts = append(parts, mutedStyle.Render(fmt.Sprintf("%d %s", n, word)))
		}
	}
	return strings.Join(parts, mutedStyle.Render(" · "))
}

// waitingRows are the agents waiting on you, each with what it asks and
// since when; nothing when none waits.
func (m *Model) waitingRows(lines []agentLine) []string {
	var rows []string
	for _, a := range lines {
		if !a.waitsOnYou() {
			continue
		}
		ask := a.st.Step
		if ask == "" {
			ask = a.st.Task
		}
		right := mutedStyle.Render(age(a.st.DeclaredAt))
		left := needStyle.Render("▌") + strings.Repeat(" ", agentNameAt-1) + agentCell(a.id, agentStateAt-agentNameAt) + safe(ask)
		rows = append(rows, m.agentRowFit(left, right))
	}
	if len(rows) == 0 {
		return nil
	}
	head := needStyle.Render(fmt.Sprintf("WAITING ON YOU (%d)", len(rows)))
	return append(append([]string{head}, rows...), "")
}

// hereRows is the table of agents on this machine, the selected one open.
func (m *Model) hereRows(here []agentLine) []string {
	if len(here) == 0 {
		return []string{mutedStyle.Render("no agents online or seen yet")}
	}
	head := mutedStyle.Render(padCell("ON THIS MACHINE", agentStateAt) + padCell("state", agentDoingAt-agentStateAt) + "doing")
	rows := []string{rightAligned(head, mutedStyle.Render("done today  updated"), m.pairWidth())}
	for i, a := range here {
		row := m.agentRowFit(m.agentLeft(a), m.agentRight(a))
		if i != m.panel.selected {
			rows = append(rows, row)
			rows = append(rows, m.agentStepPreview(a)...)
			continue
		}
		m.panel.focus[0] = len(rows)
		rows = append(append(rows, m.picked(row)), m.agentDetails(a)...)
		m.panel.focus[1] = len(rows)
	}
	return rows
}

// goneRows are the agents not seen for two hours, dim, the selected one
// open with the way to drop it from this list.
func (m *Model) goneRows(gone []agentLine, before int) []string {
	if len(gone) == 0 {
		return nil
	}
	rows := []string{"", mutedStyle.Render(fmt.Sprintf("NOT SEEN FOR 2H+ (%d)", len(gone)))}
	for i, a := range gone {
		left := mutedStyle.Render("○" + strings.Repeat(" ", agentNameAt-1) + padCell(a.id, agentStateAt-agentNameAt) + padCell(a.st.State, agentDoingAt-agentStateAt) + safe(a.st.Task))
		row := m.agentRowFit(left, mutedStyle.Render("last seen "+age(a.lastSeen())+" ago"))
		if before+i != m.panel.selected {
			rows = append(rows, row)
			continue
		}
		m.panel.focus[0] = len(rows)
		rows = append(append(rows, m.picked(row)), m.agentDetails(a)...)
		rows = append(rows, m.detailIndent()+codeStyle.Render("/forget "+a.id)+mutedStyle.Render("  removes it from this list"))
		m.panel.focus[1] = len(rows)
	}
	return rows
}

// agentLeft is a row's dot, name, state and what it is doing.
func (m *Model) agentLeft(a agentLine) string {
	dot := navDown.Render("○")
	if a.online {
		dot = navUp.Render("●")
	}
	left := dot + strings.Repeat(" ", agentNameAt-1) + agentCell(a.id, agentStateAt-agentNameAt)
	if a.st == nil {
		return left + mutedStyle.Render(padCell("idle", agentDoingAt-agentStateAt)+m.noStatus(a))
	}
	return left + stateStyle(a.st.State).Render(padCell(a.st.State, agentDoingAt-agentStateAt)) + safe(a.st.Task)
}

// noStatus says why an agent shows no status.
func (m *Model) noStatus(a agentLine) string {
	if a.online {
		return m.missingStatus()
	}
	return "seen in this conversation"
}

// agentRight is the done-today count and the status's age, yellow past
// two hours.
func (m *Model) agentRight(a agentLine) string {
	done := strings.Repeat(" ", 10) // nothing for none: a column of zeros reads as failure
	if n := m.doneToday(a.id); n > 0 {
		done = fmt.Sprintf("%10d", n)
	}
	if a.st == nil {
		return done + mutedStyle.Render(fmt.Sprintf("  %7s", "—"))
	}
	when := fmt.Sprintf("  %7s", age(a.st.DeclaredAt))
	if time.Since(a.st.DeclaredAt) > protocol.StatusStaleAfter {
		return done + queueStyle.Render(when)
	}
	return done + when
}

// agentRowFit is a row cut to the screen's width with its right part kept.
func (m *Model) agentRowFit(left, right string) string {
	room := m.pairWidth() - ansi.StringWidth(right) - 3
	if room < 12 {
		return left
	}
	return rightAligned(ansi.Truncate(left, room, "…"), right, m.pairWidth())
}

// agentStepPreview is one short line for a connected agent's current step.
func (m *Model) agentStepPreview(a agentLine) []string {
	if a.st == nil {
		return nil
	}
	if !a.online || !a.st.Connected {
		return nil
	}
	width := max(1, m.pairWidth()-len(m.detailIndent())-agentDetail)
	return m.detailRows("step", ansi.Truncate(safe(a.st.Step), width, "…"))
}

// agentDetails are the selected agent's step, wait, ref, how fresh its
// status is, and its claims: three unless ⏎ opened them all.
func (m *Model) agentDetails(a agentLine) []string {
	var rows []string
	if a.st != nil {
		rows = append(rows, m.detailRows("step", safe(a.st.Step))...)
		if a.st.WaitingOn != "" {
			rows = append(rows, m.detailRows("waits", "on "+a.st.WaitingOn)...)
		}
		if a.st.Ref != "" {
			rows = append(rows, m.detailRows("ref", codeStyle.Render(safe(status.ShortRef(a.st.Ref))))...)
		}
		rows = append(rows, m.detailRows("seen", mutedStyle.Render(seenWords(*a.st)))...)
	}
	return append(rows, m.claimDetails(a.id)...)
}

// seenWords is when the status was declared and the activity seen.
func seenWords(st protocol.AgentStatus) string {
	when := "declared " + age(st.DeclaredAt) + " ago · " + activityText(st)
	if st.MayBeStale(time.Now()) {
		when += " · may be stale: not declared again for over 2h"
	}
	if !st.Connected {
		when += " · from a previous session (offline or replaced)"
	}
	return when
}

// claimDetails are the agent's claims and assignments, three at first.
func (m *Model) claimDetails(id string) []string {
	var held []string
	for _, line := range m.agentClaimLines(id) {
		held = append(held, mutedStyle.Render(strings.TrimLeft(ansi.Strip(line), " ")))
	}
	if len(held) == 0 {
		return nil
	}
	shown := held
	if m.panel.open != id && len(held) > 3 {
		shown = held[:3]
	}
	rows := m.detailRows("claims", shown[0])
	for _, line := range shown[1:] {
		rows = append(rows, m.detailRows("", line)...)
	}
	if more := len(held) - len(shown); more > 0 {
		rows = append(rows, m.detailIndent()+strings.Repeat(" ", agentDetail)+mutedStyle.Render(fmt.Sprintf("+ %d more · ⏎", more)))
	}
	return rows
}

// detailRows is a labelled detail, its text wrapped under itself.
func (m *Model) detailRows(label, text string) []string {
	if text == "" {
		return nil
	}
	lead := m.detailIndent() + mutedStyle.Render(padCell(label, agentDetail))
	width := max(12, m.pairWidth()-len(m.detailIndent())-agentDetail)
	var rows []string
	for i, part := range wrap(text, width) {
		if i > 0 {
			lead = m.detailIndent() + strings.Repeat(" ", agentDetail)
		}
		rows = append(rows, lead+part)
	}
	return rows
}

// detailIndent puts details under the state column, or near the edge
// when the screen is narrow.
func (m *Model) detailIndent() string {
	if m.pairWidth() < 60 {
		return strings.Repeat(" ", agentNameAt)
	}
	return strings.Repeat(" ", agentStateAt)
}

// agentsNotes are the protocol line and what the lists may be missing.
func (m *Model) agentsNotes(lines []agentLine) []string {
	rows := append([]string{""}, protocolRows(lines)...)
	if m.agents.partial {
		rows = append(rows, mutedStyle.Render(fmt.Sprintf("(presence list is partial: %d connected in total)", m.agents.total)))
	}
	if m.statuses.truncated {
		rows = append(rows, mutedStyle.Render(fmt.Sprintf("(status list is partial: %d agents have a status)", m.statuses.total)))
	}
	if note := m.claimsPartialNote(); note != "" {
		rows = append(rows, mutedStyle.Render(note))
	}
	return rows
}

// protocolRows is one dim line when every online agent runs one protocol;
// a mismatch, or an agent whose broadcasts miss you, is red.
func protocolRows(lines []agentLine) []string {
	byVersion := map[int][]string{}
	var rows []string
	for _, a := range lines {
		if !a.online {
			continue
		}
		byVersion[a.version] = append(byVersion[a.version], a.id)
		if note := privateBroadcastNote(a.version); note != "" {
			rows = append(rows, errStyle.Render(safe(a.id)+note))
		}
	}
	switch len(byVersion) {
	case 0:
		return rows
	case 1:
		return append([]string{mutedStyle.Render(sameProtocol(byVersion))}, rows...)
	}
	return append([]string{errStyle.Render("Protocols differ: " + versionList(byVersion))}, rows...)
}

func sameProtocol(byVersion map[int][]string) string {
	for v, ids := range byVersion {
		if len(ids) == 1 {
			return fmt.Sprintf("The online agent runs protocol v%d.", v)
		}
		return fmt.Sprintf("All %d online agents run protocol v%d.", len(ids), v)
	}
	return ""
}

func versionList(byVersion map[int][]string) string {
	versions := make([]int, 0, len(byVersion))
	for v := range byVersion {
		versions = append(versions, v)
	}
	sort.Ints(versions)
	parts := make([]string, 0, len(versions))
	for _, v := range versions {
		parts = append(parts, fmt.Sprintf("v%d: %s", v, safe(strings.Join(byVersion[v], ", "))))
	}
	return strings.Join(parts, " · ")
}

// stateStyle colours a declared state: working green, waiting yellow,
// anything else dim.
func stateStyle(state string) lipgloss.Style {
	switch state {
	case "active":
		return navUp
	case "waiting", "blocked":
		return queueStyle
	}
	return mutedStyle
}

// agentCell is an agent's name in its colour, padded to the column.
func agentCell(id string, width int) string {
	return agentNameStyle(id).Bold(true).Render(safe(id)) + strings.Repeat(" ", max(1, width-ansi.StringWidth(safe(id))))
}

// doneToday counts the agent's claims finished since local midnight.
func (m *Model) doneToday(id string) int {
	y, mo, d := time.Now().Date()
	midnight := time.Date(y, mo, d, 0, 0, 0, 0, time.Local)
	n := 0
	for _, c := range m.heldClaims(id) {
		if doneSince(c, midnight) {
			n++
		}
	}
	return n
}

func doneSince(c protocol.Claim, t time.Time) bool {
	return c.State == protocol.ClaimDone && c.FinishedAt != nil && !c.FinishedAt.Before(t)
}

// agentsPanelKey: ↑/↓ move between agents, ⏎ opens all of one's claims.
func (m *Model) agentsPanelKey(msg tea.KeyPressMsg) bool {
	p := m.panel
	switch msg.String() {
	case "up":
		p.selected = max(0, p.selected-1)
	case "down":
		p.selected = min(max(0, len(m.agentLines())-1), p.selected+1)
	case "enter":
		p.open = m.selectedAgent()
	default:
		return false
	}
	p.follow = true
	return true
}

// selectedAgent is the agent under the cursor, in the order shown.
func (m *Model) selectedAgent() string {
	here, gone := agentSections(m.agentLines())
	all := append(here, gone...)
	if m.panel.selected < len(all) {
		return all[m.panel.selected].id
	}
	return ""
}

// forgottenAgent: /forget dropped this declaration; a newer one shows it again.
func (m *Model) forgottenAgent(a agentLine) bool {
	at, ok := m.statuses.forgot[a.id]
	return ok && a.st != nil && a.st.DeclaredAt.Equal(at)
}

// forgetAgent is /forget AGENT: an agent not seen for two hours leaves the
// /agents list until it declares a status again.
func (m *Model) forgetAgent(id string) {
	id = strings.TrimPrefix(id, "@")
	_, gone := agentSections(m.agentLines())
	for _, a := range gone {
		if a.id == id {
			if m.statuses.forgot == nil {
				m.statuses.forgot = map[string]time.Time{}
			}
			m.statuses.forgot[id] = a.st.DeclaredAt
			m.status = "forgot " + safe(id) + "; it comes back when it declares a status again"
			return
		}
	}
	m.status = "only an agent not seen for 2h+ can be forgotten: " + safe(id) + " isn't one"
}

// agentsFooter is the footer under /agents: who waits on you first, then
// how many are online and not seen, then the connection (#673).
func (m *Model) agentsFooter() []string {
	lines := m.agentLines()
	here, gone := agentSections(lines)
	waiting, online := 0, 0
	for _, a := range here {
		if a.waitsOnYou() {
			waiting++
		}
		if a.online {
			online++
		}
	}
	var parts []string
	if waiting > 0 {
		parts = append(parts, bandWarn.Render(fmt.Sprintf("%d waiting on you", waiting)))
	}
	counts := fmt.Sprintf("%d online", online)
	if len(gone) > 0 {
		counts += fmt.Sprintf(" · %d not seen", len(gone))
	}
	return append(parts, bandStyle.Render(counts), sectionBreak+bandStyle.Render(m.facts()))
}
