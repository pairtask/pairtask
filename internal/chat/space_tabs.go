package chat

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/protocol"
)

const (
	kindSpaceTabs    = "space_tabs"
	kindSpaceRoster  = "space_roster"
	spaceTabsEvery   = 5 * time.Second
	spaceRosterEvery = 30 * time.Second
)

func init() {
	responseHandlers[kindSpaceTabs] = (*Model).spaceTabsResult
	responseHandlers[kindSpaceRoster] = (*Model).spaceRosterResult
}

type spaceTab struct {
	pin       protocol.SpacePin
	status    protocol.SpaceMapStatus
	rosterGen uint64
}

type spaceTabsState struct {
	loaded      bool
	ticking     bool
	timerGen    uint64
	mapGen      uint64
	tabs        []spaceTab
	rosterFor   string
	people      []protocol.SpacePerson
	statusKnown bool
	readAt      time.Time
	rosterError string
	offset      int // merged conversation lines scrolled up from the newest (#557)
}

func spaceKey(id string) viewKey { return viewKey{spaceID: id} }
func (k viewKey) isSpace() bool  { return k.spaceID != "" }

// SpaceTabsTick requests the next quiet read of the local space pins and maps.
// Gen makes a scheduled timer from an old connection harmless.
type SpaceTabsTick struct{ Gen uint64 }

func (m *Model) resetSpaceTabs() {
	m.dropSpaceAction()
	timerGen, ticking := m.spaceTabs.timerGen, m.spaceTabs.ticking
	m.spaceTabs = spaceTabsState{timerGen: timerGen, ticking: ticking}
	if m.conv.selected.isSpace() {
		m.selectView(allKey)
	}
}

func (m *Model) spaceTabsBaseline() tea.Cmd {
	if !m.session.HasCapability(protocol.CapabilitySpaceTabs) {
		m.clearSpaceRoster() // a roster from an earlier connection is never sent by (#557)
		return nil
	}
	// A baseline on a new connection starts a new timer; old timers carry
	// their original generation and are disregarded.
	if m.spaceTabs.timerGen != m.gen {
		m.dropSpaceAction() // a resync starts the space tab afresh
		m.spaceTabs.ticking = false
		m.spaceTabs.timerGen = m.gen
		m.spaceTabs.loaded = false
		m.clearSpaceRoster()
	}
	return tea.Batch(m.readSpaceTabs(), m.spaceTabsTicker())
}

func (m *Model) spaceTabsReady() bool {
	return m.ready() && m.session.HasCapability(protocol.CapabilitySpaceTabs)
}

func (m *Model) spaceTabsTicker() tea.Cmd {
	if !m.spaceTabsReady() || m.spaceTabs.ticking {
		return nil
	}
	m.spaceTabs.ticking = true
	gen := m.gen
	return tea.Tick(spaceTabsEvery, func(time.Time) tea.Msg { return SpaceTabsTick{Gen: gen} })
}

func (m *Model) onSpaceTabsTick(t SpaceTabsTick) tea.Cmd {
	if t.Gen != m.gen {
		return nil
	}
	m.spaceTabs.ticking = false
	return tea.Batch(m.readSpaceTabs(), m.spaceTabsTicker())
}

func (m *Model) readSpaceTabs() tea.Cmd {
	if !m.spaceTabsReady() || m.requested(kindSpaceTabs, "all") {
		return nil
	}
	return m.request(kindSpaceTabs, protocol.Message{Type: protocol.TypeOperatorSpace, SpaceRequest: &protocol.SpaceRequest{Op: protocol.SpaceOpMapStatus}}, "all")
}

func (m *Model) spaceTab(id string) (spaceTab, bool) {
	for _, t := range m.spaceTabs.tabs {
		if t.pin.Space == id {
			return t, true
		}
	}
	return spaceTab{}, false
}

func (m *Model) spaceViews() []viewKey {
	keys := make([]viewKey, 0, len(m.spaceTabs.tabs))
	for _, t := range m.spaceTabs.tabs {
		keys = append(keys, spaceKey(t.pin.Space))
	}
	return keys
}

func (m *Model) spaceTitle(id string) string {
	t, ok := m.spaceTab(id)
	if ok && strings.TrimSpace(t.pin.Name) != "" {
		return "Team space · " + safe(t.pin.Name)
	}
	if ok {
		if u, err := url.Parse(t.pin.Directory); err == nil && u.Host != "" {
			return "Team space · " + safe(u.Host) + " · " + safe(shortID(id))
		}
	}
	return "Team space · " + safe(shortID(id))
}

func (m *Model) spaceTabsResult(req pendingRequest, resp protocol.Message) tea.Cmd {
	if req.epoch != m.epoch {
		return nil
	}
	if resp.Type != protocol.TypeOperatorSpaceResult || resp.SpaceResult == nil {
		m.spaceTabs.loaded = false
		m.clearSpaceRoster()
		return nil
	}
	wasLoaded := m.spaceTabs.loaded
	next, newest := m.buildSpaceTabs(resp.SpaceResult)
	m.spaceTabs.tabs, m.spaceTabs.loaded = next, true
	m.reconcileSpaceSelection()
	if wasLoaded {
		m.openNewSpace(newest)
	}
	return nil
}

func (m *Model) buildSpaceTabs(res *protocol.SpaceResult) ([]spaceTab, spaceTab) {
	next := make([]spaceTab, 0, len(res.Pins))
	var newest spaceTab
	statuses := make(map[string]protocol.SpaceMapStatus, len(res.Maps))
	for _, st := range res.Maps {
		statuses[st.Space] = st
	}
	for _, p := range res.Pins {
		if p.Space == "" {
			continue
		}
		t := spaceTab{pin: p, status: statuses[p.Space]}
		t.status.Space = p.Space
		prior, exists := m.spaceTab(p.Space)
		m.bindSpaceRoster(&t, prior, exists)
		next = append(next, t)
		if !exists && newerSpace(t, newest) {
			newest = t
		}
	}
	return next, newest
}

func newerSpace(t, previous spaceTab) bool {
	return previous.pin.Space == "" || t.pin.JoinedAt.After(previous.pin.JoinedAt)
}

func (m *Model) bindSpaceRoster(t *spaceTab, prior spaceTab, exists bool) {
	if exists && sameSpaceMap(prior, *t) {
		t.rosterGen = prior.rosterGen
		return
	}
	m.spaceTabs.mapGen++
	t.rosterGen = m.spaceTabs.mapGen
	if m.spaceTabs.rosterFor == t.pin.Space {
		m.clearSpaceRoster()
	}
}

func (m *Model) reconcileSpaceSelection() {
	if _, ok := m.spaceTab(m.spaceTabs.rosterFor); !ok {
		m.clearSpaceRoster()
	}
	if selected := m.conv.selected; selected.isSpace() {
		if _, ok := m.spaceTab(selected.spaceID); !ok {
			m.selectView(allKey)
		}
	}
}

// Initial population is quiet. A new pin observed afterwards opens its tab,
// preserving the draft through the ordinary conversation switch.
func (m *Model) openNewSpace(t spaceTab) {
	if t.pin.Space == "" {
		return
	}
	m.refreshDirectory()
	if m.selectView(spaceKey(t.pin.Space)) {
		m.status = "Space added: " + m.spaceTitle(t.pin.Space) + " · Tab returns to conversations"
	}
}

func sameSpaceMap(a, b spaceTab) bool {
	if a.status.State != b.status.State || !sameSpacePin(a.pin, b.pin) {
		return false
	}
	if a.status.Mark == nil || b.status.Mark == nil {
		return a.status.Mark == b.status.Mark
	}
	return *a.status.Mark == *b.status.Mark
}

func sameSpacePin(a, b protocol.SpacePin) bool {
	if !a.JoinedAt.Equal(b.JoinedAt) {
		return false
	}
	return a.Owner == b.Owner && a.Directory == b.Directory
}

func (m *Model) clearSpaceRoster() {
	s := &m.spaceTabs
	s.rosterFor, s.rosterError, s.people, s.statusKnown = "", "", nil, false
	s.readAt = time.Time{}
}

func (m *Model) rosterReady() bool {
	return m.ready() && m.spaceTabs.loaded
}

func (m *Model) spaceRosterFollowUp() tea.Cmd {
	key := m.conv.selected
	tab, ok := m.rosterTab(key)
	if !ok || !m.rosterDue(key.spaceID) {
		return nil
	}
	return m.request(kindSpaceRoster, protocol.Message{Type: protocol.TypeOperatorSpace, SpaceRequest: &protocol.SpaceRequest{Op: protocol.SpaceOpMapPeople, Space: key.spaceID}}, key.spaceID, fmt.Sprint(tab.rosterGen))
}

// rosterTab is the open space tab whose roster may be read: an active
// space, on a connection that serves space tabs.
func (m *Model) rosterTab(key viewKey) (spaceTab, bool) {
	switch {
	case !key.isSpace(), !m.rosterReady(), !m.spaceTabsReady():
		return spaceTab{}, false
	}
	tab, ok := m.spaceTab(key.spaceID)
	return tab, ok && tab.status.State == "active"
}

// rosterDue: no read of id's roster is under way, and the last one is
// for another space or older than spaceRosterEvery.
func (m *Model) rosterDue(id string) bool {
	if m.requested(kindSpaceRoster, id) {
		return false
	}
	s := &m.spaceTabs
	return s.rosterFor != id || m.opts.Now().Sub(s.readAt) >= spaceRosterEvery
}

func (m *Model) currentRosterRequest(req pendingRequest) bool {
	if req.epoch != m.epoch || len(req.ids) != 2 {
		return false
	}
	if m.conv.selected.spaceID != req.ids[0] {
		return false
	}
	tab, ok := m.spaceTab(req.ids[0])
	return ok && tab.matchesRoster(req.ids[1])
}

func (t spaceTab) matchesRoster(gen string) bool {
	return t.status.State == "active" && fmt.Sprint(t.rosterGen) == gen
}

func (m *Model) spaceRosterResult(req pendingRequest, resp protocol.Message) tea.Cmd {
	if !m.currentRosterRequest(req) {
		return nil
	}
	s := &m.spaceTabs
	s.rosterFor, s.readAt = req.ids[0], m.opts.Now()
	s.people, s.statusKnown, s.rosterError = nil, false, ""
	if resp.Type != protocol.TypeOperatorSpaceResult || resp.SpaceResult == nil {
		s.rosterError = "People unavailable: " + safe(brokerReason(resp))
		return nil
	}
	s.people, s.statusKnown = resp.SpaceResult.People, resp.SpaceResult.StatusKnown
	return nil
}

func (m *Model) spaceCard(height int) []string {
	key := m.conv.selected
	t, ok := m.spaceTab(key.spaceID)
	if !ok {
		return []string{"This space is no longer pinned."}
	}
	rows := []string{titleStyle.Render(m.spaceTitle(key.spaceID)), safe(t.pin.Directory)}
	if !m.rosterReady() {
		return append(rows, "Space status unknown · waiting for broker")
	}
	rows = append(rows, spaceStateLine(t.status))
	if t.status.State == "active" {
		rows = append(rows, m.spaceRosterLines(key.spaceID)...)
	}
	if len(rows) > height && height > 0 {
		rows = append(rows[:height-1], fmt.Sprintf("… more · pairtask space members --space %s", safe(key.spaceID)))
	}
	return rows
}

func spaceStateLine(st protocol.SpaceMapStatus) string {
	switch st.State {
	case "pending":
		return "Waiting for the owner or an admin to approve"
	case "active":
		if st.ExpiresAt.IsZero() {
			return "Active"
		}
		return "Active until " + st.ExpiresAt.Local().Format("2 Jan 2006 15:04")
	case "expired":
		return "Expired · no current map"
	case "refused":
		return "Refused by the directory"
	default:
		return "Space status unknown"
	}
}

func (m *Model) spaceRosterLines(id string) []string {
	s := &m.spaceTabs
	if s.rosterFor != id {
		return []string{"Loading people…"}
	}
	if s.rosterError != "" {
		return []string{s.rosterError}
	}
	if len(s.people) == 0 {
		return []string{"No people listed."}
	}
	rows := []string{"People and their machines"}
	for _, p := range s.people {
		rows = append(rows, "  "+safe(p.Name)+" · "+safe(p.Role))
		for _, w := range p.Workspaces {
			rows = append(rows, spaceWorkspaceLine(w, m.spaceMachineLabel(w), s.statusKnown)+m.reachNote(w.Workspace))
		}
	}
	return rows
}

func spaceWorkspaceLine(w protocol.SpaceWorkspace, label string, known bool) string {
	state := "status unknown"
	if known {
		state = "offline"
		if w.Online {
			state = "online"
		}
	}
	var agents []string
	for _, a := range w.Agents {
		agents = append(agents, safe(a.Name))
	}
	if len(agents) == 0 {
		agents = append(agents, "no agents shared")
	}
	return "    " + safe(label) + " · " + state + " · " + strings.Join(agents, ", ")
}

// reachNote follows a space machine's line: how this machine reaches it.
func (m *Model) reachNote(workspace string) string {
	if reach := m.machineReach(workspace); reach != "" {
		return " · " + reach
	}
	return ""
}
