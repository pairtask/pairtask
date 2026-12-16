package chat

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pairtask/pairtask/internal/protocol"
)

// The nav (the home desktop's canvas frames TuiNavRoom, TuiNavMachine and
// TuiNavNarrow, and its amendments of 2026-12-08): every place the
// operator can open, in one order, numbered once. Wide, it is the left
// column: All; ROOMS; THIS MACHINE and its agents; DIRECT PEERS, each with
// the agents it shares under it; SPACES, each with its hosts by owner and
// their agents under them. Narrow, it is the top strip: the same order,
// top-level items only, with the same numbers, so changing width never
// renumbers. A number opens its item: a conversation, or, for an agent on
// another machine, that machine's conversation with "@agent " typed.

// The nav's groups, in order.
const (
	navAll = iota
	navRooms
	navHere
	navPeers
	navSpaces
)

// navKind is what a row opens.
type navKind int

const (
	navConv  navKind = iota // a conversation
	navHost                 // a machine a space lists
	navAgent                // an agent on another machine
)

// navTone is a machine's state, as its glyph and colour say it.
type navTone int

const (
	toneUp      navTone = iota // reachable
	toneDown                   // unpaired or offline
	toneAway                   // paired, meant to connect, and failing
	toneNeutral                // no state to show
)

// navItem is one row of the nav.
type navItem struct {
	kind    navKind
	group   int
	num     int
	depth   int // 0, 2 or 4 cells in
	key     viewKey
	agent   string // navAgent: the name its number types
	prefix  string // navAgent: what its number types, "@name " or "@name@machine "
	blocked string // navAgent: why its space reach does not admit a prefill
	view    ConversationView
	glyph   string
	tone    navTone
	name    string
	aside   string // dim words after the name: a hosted room's "@machine", or "no name set"
	owner   string
	right   string // a state ("unpaired", "away 2h", "offline") or "N hosts"
	unread  int
	needs   int
	notes   []navNote // dim, unnumbered lines under the row, in the column only (#673)
}

// navNote is a line under a row that opens nothing: "2 agents not shared",
// "+ machine, above".
type navNote struct {
	depth int
	text  string
}

// navItems is the nav in order, numbered.
func (m *Model) navItems() []navItem {
	n := m.navParts()
	items := append([]navItem{n.all}, n.rooms...)
	items = append(items, n.here...)
	items = append(items, n.peers...)
	items = append(items, n.spaces...)
	for i := range items {
		items[i].num = i + 1
	}
	return items
}

// navParts are the nav's groups before numbering.
type navParts struct {
	all                        navItem
	rooms, here, peers, spaces []navItem
}

func (m *Model) navParts() navParts {
	b := navBuilder{m: m, owners: m.rosterOwners(), managed: map[string][]protocol.PairingContactView{}}
	for _, e := range m.conversationEntries() {
		if !e.view.Hidden {
			b.add(e)
		}
	}
	direct := map[viewKey]bool{}
	for _, p := range b.n.peers {
		direct[p.key] = true
	}
	for _, key := range b.spaceKeys {
		b.n.spaces = append(b.n.spaces, listedAbove(m.spaceItems(key, b.managed[key.spaceID]), direct)...)
	}
	markHosts(b.n.spaces, b.n.peers, m.conv.selected)
	return b.n
}

// navBuilder sorts the conversations into the nav's groups; a space's
// rows wait until every space-made pairing is known.
type navBuilder struct {
	m         *Model
	n         navParts
	owners    map[string]string
	managed   map[string][]protocol.PairingContactView // space-made pairings, by their space
	spaceKeys []viewKey
}

func (b *navBuilder) add(e conversationEntry) {
	m := b.m
	switch {
	case e.view.All:
		b.n.all = m.convItem(navAll, e, "*", "All")
	case e.key.isRoom():
		b.n.rooms = append(b.n.rooms, m.convItem(navRooms, e, "#", e.key.room))
	case e.key.isHosted(): // a room on a paired machine sits with the rooms (#673)
		b.n.rooms = append(b.n.rooms, m.hostedItem(e))
	case e.key.isSpace():
		b.spaceKeys = append(b.spaceKeys, e.key)
	case e.key.isContact():
		b.addContact(e)
	default:
		b.n.here = append(b.n.here, m.convItem(navHere, e, "·", viewID(e.key)))
	}
}

// hostedItem is a room on a paired machine, "# room @machine".
func (m *Model) hostedItem(e conversationEntry) navItem {
	it := m.convItem(navRooms, e, "#", e.key.room)
	if c, ok := m.contact(e.key.contact); ok {
		it.aside = "@" + safe(navMachineName(c))
	}
	it.unread = e.view.Unread
	return it
}

// addContact puts a pairing a space made under that space, and the rest
// under DIRECT PEERS.
func (b *navBuilder) addContact(e conversationEntry) {
	if space, ok := b.m.managedSpace(e.key); ok {
		c, _ := b.m.contact(e.key.contact)
		b.managed[space] = append(b.managed[space], c)
		return
	}
	b.n.peers = append(b.n.peers, b.m.peerItems(e, b.owners)...)
}

// listedAbove takes out of a space's rows each host DIRECT PEERS lists
// already, with its agents, and names them once under the space instead:
// "+ machine, above" (#673). The space's host count keeps them.
func listedAbove(items []navItem, direct map[viewKey]bool) []navItem {
	out := items[:1:1]
	var above []string
	skipping := false
	for _, it := range items[1:] {
		if it.kind == navHost {
			skipping = it.key.isContact() && direct[it.key]
			if skipping {
				above = append(above, ansi.Strip(it.name))
			}
		}
		if !skipping {
			out = append(out, it)
		}
	}
	if len(above) > 0 {
		last := &out[len(out)-1] // after the space's other hosts, as its last line
		last.notes = append(last.notes, navNote{depth: 2, text: "+ " + strings.Join(above, ", ") + ", above"})
	}
	return out
}

// markHosts puts the selection band on a host whose pairing is open, when
// the nav doesn't list that pairing under DIRECT PEERS already.
func markHosts(spaces, peers []navItem, selected viewKey) {
	direct := map[viewKey]bool{}
	for _, p := range peers {
		direct[p.key] = true
	}
	for i := range spaces {
		spaces[i].view.Selected = spaces[i].view.Selected || hostOpen(spaces[i], selected, direct)
	}
}

// hostOpen: a host row whose own pairing is the open conversation.
func hostOpen(h navItem, selected viewKey, direct map[viewKey]bool) bool {
	if h.kind != navHost || h.key != selected {
		return false
	}
	return selected.isContact() && !direct[h.key]
}

// convItem is a conversation's row.
func (m *Model) convItem(group int, e conversationEntry, glyph, name string) navItem {
	return navItem{kind: navConv, group: group, key: e.key, view: e.view, glyph: glyph, name: safe(name), tone: toneNeutral,
		unread: e.view.Unread, needs: m.needsAckIn(e.key)}
}

// needsAckIn counts the messages in a conversation that ask for an
// acknowledgment and haven't had one.
func (m *Model) needsAckIn(key viewKey) int {
	n := 0
	for _, e := range m.timeline.order {
		if needsAck(e) && m.inView(e, key) {
			n++
		}
	}
	return n
}

// needsAck: a received message that asks for an acknowledgment and
// hasn't had one.
func needsAck(e *entry) bool {
	return e.msg.AckRequested && awaitsReading(e)
}

// peerItems are a directly paired machine and the agents it shares.
func (m *Model) peerItems(e conversationEntry, owners map[string]string) []navItem {
	c, _ := m.pendingContact(e.key)
	tone, right := m.contactTone(e.key, c)
	peer := navItem{kind: navConv, group: navPeers, key: e.key, view: e.view, glyph: toneGlyph(tone), tone: tone,
		name: safe(navMachineName(c)), aside: unnamedAside(c), owner: m.otherOwner(e.key.contact, owners[e.key.contact]), right: right, unread: e.view.Unread}
	items := []navItem{peer}
	if t := m.contacts.threads[e.key.contact]; t != nil {
		for _, a := range t.directory {
			items = append(items, agentItem(agentAt{group: navPeers, key: e.key, tone: tone, depth: 2}, a))
		}
	}
	return items
}

// agentItem is an agent on another machine: its number opens the
// machine's conversation with its address typed.
func agentItem(at agentAt, agent string) navItem {
	prefix := "@" + agent + " "
	if at.machine != "" {
		prefix = "@" + agent + "@" + at.machine + " "
	}
	return navItem{kind: navAgent, group: at.group, key: at.key, agent: agent, prefix: prefix, glyph: "·", tone: at.tone, name: safe(agent), depth: at.depth}
}

// agentAt is where an agent row sits: its group, its machine's
// conversation, the scope that addresses it there ("" when the
// conversation is that machine's own), its machine's state and its indent.
type agentAt struct {
	group   int
	key     viewKey
	machine string
	tone    navTone
	depth   int
}

// spaceItems are a space, its hosts other than this machine by owner, and
// their agents; managed are the pairings the space made, listed as hosts
// when its roster isn't read or doesn't list them.
func (m *Model) spaceItems(key viewKey, managed []protocol.PairingContactView) []navItem {
	space := navItem{kind: navConv, group: navSpaces, key: key, view: m.conversationView(key), glyph: "◇", tone: toneNeutral,
		name: m.navSpaceName(key.spaceID), unread: m.unreadIn(key)}
	space.view.Selected = m.conv.selected == key
	hosts, listed := m.rosterHosts(key)
	for _, c := range managed {
		if !listed[c.IdentityKey] {
			hosts = append(hosts, m.managedHost(c)...)
		}
	}
	space.right = strconv.Itoa(countHosts(hosts)) + " hosts"
	return append([]navItem{space}, hosts...)
}

// navSpaceName is a space's own name, without "Team space · ".
func (m *Model) navSpaceName(id string) string {
	return strings.TrimPrefix(m.spaceTitle(id), "Team space · ")
}

func countHosts(items []navItem) int {
	n := 0
	for _, it := range items {
		if it.kind == navHost {
			n++
		}
	}
	return n
}

// rosterHosts are the machines the space's roster lists, when it is the
// one read: each opens its pairing when this machine has one, else the
// space's conversation.
func (m *Model) rosterHosts(key viewKey) ([]navItem, map[string]bool) {
	listed := map[string]bool{}
	if m.spaceTabs.rosterFor != key.spaceID {
		return nil, listed
	}
	self := m.selfIdentity()
	scopes := m.hostScopes()
	var items []navItem
	for _, p := range m.spaceTabs.people {
		for _, w := range p.Workspaces {
			if w.Workspace == self {
				continue
			}
			listed[w.Workspace] = true
			items = append(items, m.hostItems(key, p, w, scopes[w.Workspace])...)
		}
	}
	return items, listed
}

// hostScopes are the scopes a space draft tags each roster machine by, as
// the space tab's own picker does: its name, else four hex of its key,
// else its full key, whichever names it alone.
func (m *Model) hostScopes() map[string]string {
	machines := m.otherMachines(m.spaceTabs.people)
	scopes := make(map[string]string, len(machines))
	for i, mc := range machines {
		scopes[mc.key] = qualifier(machines, i)
	}
	return scopes
}

// offlineWord is how a host the roster doesn't show online is marked:
// "offline" when the Pairbook keeps status, else nothing, since nothing is
// known (#612).
func (m *Model) offlineWord() string {
	if m.spaceTabs.statusKnown {
		return "offline"
	}
	return ""
}

// hostItems are one host and its agents.
func (m *Model) hostItems(space viewKey, p protocol.SpacePerson, w protocol.SpaceWorkspace, scope string) []navItem {
	host := navItem{kind: navHost, group: navSpaces, depth: 2, key: space, name: safe(w.Name), owner: m.otherOwner(w.Workspace, p.Name), tone: toneDown, right: m.offlineWord()}
	if w.Name == "" {
		host.name, host.aside = machineShortID(w.Workspace), noNameSet
	}
	machine := scope
	if w.Online {
		host.tone, host.right = toneUp, ""
	}
	if c, ok := m.contact(w.Workspace); ok {
		host.key = contactKey(w.Workspace)
		host.tone, host.right = m.contactTone(host.key, c)
		machine = ""
	}
	host.glyph = toneGlyph(host.tone)
	items := []navItem{host}
	at := agentAt{group: navSpaces, key: host.key, machine: machine, tone: host.tone, depth: 4}
	unshared := 0
	for _, a := range w.Agents {
		item := spaceHostAgent(at, a)
		if item.blocked == notSharedHere {
			unshared++ // counted under the host, not listed (#673)
			continue
		}
		items = append(items, item)
	}
	if unshared > 0 {
		items[0].notes = append(items[0].notes, navNote{depth: 4, text: unsharedWords(unshared)})
	}
	return append(items, m.sharedAgentItems(at, w.Workspace, items)...)
}

// notSharedHere is why a space lists a host's agent this machine can't write
// to: its operator didn't share it with this machine.
const notSharedHere = "not shared with this machine"

// unsharedWords counts a host's agents not shared with this machine.
func unsharedWords(n int) string {
	if n == 1 {
		return "1 agent not shared"
	}
	return strconv.Itoa(n) + " agents not shared"
}

// sharedAgentItems are the agents a paired machine shares with this one
// that listed doesn't hold yet. A machine lists agents in a space only when
// its operator advertises them there; the ones it shares over its pairing
// can be written to all the same, so they are shown under it too. None for
// a machine that isn't paired: its conversation isn't its own.
func (m *Model) sharedAgentItems(at agentAt, contact string, listed []navItem) []navItem {
	t := m.contacts.threads[contact]
	if t == nil || !at.key.isContact() {
		return nil
	}
	at.machine = "" // the conversation is that machine's own
	var items []navItem
	for _, a := range t.directory {
		if !slices.ContainsFunc(listed, func(it navItem) bool { return it.kind == navAgent && it.agent == a }) {
			items = append(items, agentItem(at, a))
		}
	}
	return items
}

// spaceHostAgent keeps advertised agents visible in the nav but makes
// explicit reach refusals read-only, just as the space's picker does.
func spaceHostAgent(at agentAt, a protocol.SpaceAgent) navItem {
	item := agentItem(at, a.Name)
	if problem := spaceAgentProblem(a); problem != "" {
		item.blocked, item.right = problem, navReachLabel(problem)
		item.tone = toneDown
	}
	return item
}

func navReachLabel(problem string) string {
	switch problem {
	case notSharedHere:
		return "not shared"
	case sharingUnknown:
		return "sharing not confirmed"
	default:
		return problem
	}
}

// managedHost is a pairing a space made that its roster doesn't list now.
func (m *Model) managedHost(c protocol.PairingContactView) []navItem {
	key := contactKey(c.IdentityKey)
	tone, right := m.contactTone(key, c)
	host := []navItem{{kind: navHost, group: navSpaces, depth: 2, key: key, glyph: toneGlyph(tone), tone: tone, name: safe(navMachineName(c)), aside: unnamedAside(c), right: right}}
	at := agentAt{group: navSpaces, key: key, tone: tone, depth: 4}
	return append(host, m.sharedAgentItems(at, c.IdentityKey, nil)...)
}

// managedSpace is the space that made a contact's pairing, when one did
// and the nav shows it.
func (m *Model) managedSpace(key viewKey) (string, bool) {
	c, ok := m.contact(key.contact)
	if !ok || !fromSpace(c) {
		return "", false
	}
	space := spaceOfPairing(c)
	if space == "" && m.rosterLists(c.IdentityKey) {
		space = m.spaceTabs.rosterFor
	}
	if space == "" {
		return "", false
	}
	_, shown := m.spaceTab(space)
	return space, shown && !m.conv.hidden[spaceKey(space)]
}

// fromSpace: a space made c's pairing, and manages it or did.
func fromSpace(c protocol.PairingContactView) bool {
	return c.SpaceManaged || c.MadeBySpace != ""
}

// spaceOfPairing is the space c's pairing came from: the one that made it
// (#612), else the one its relay route goes through.
func spaceOfPairing(c protocol.PairingContactView) string {
	if c.MadeBySpace != "" {
		return c.MadeBySpace
	}
	return relaySpaceOf(c.Destination)
}

// rosterLists: the space roster read lists the workspace.
func (m *Model) rosterLists(workspace string) bool {
	for _, p := range m.spaceTabs.people {
		for _, w := range p.Workspaces {
			if w.Workspace == workspace {
				return true
			}
		}
	}
	return false
}

// relaySpaceOf is the space of a "pairbook-relay:<space>/relay/<key>"
// destination, or "".
func relaySpaceOf(destination string) string {
	rest, ok := strings.CutPrefix(destination, "pairbook-relay:")
	if !ok {
		return ""
	}
	space, _, _ := strings.Cut(rest, "/")
	return space
}

// rosterOwners are the owners the roster read names, by workspace.
func (m *Model) rosterOwners() map[string]string {
	owners := map[string]string{}
	for _, p := range m.spaceTabs.people {
		for _, w := range p.Workspaces {
			owners[w.Workspace] = p.Name
		}
	}
	return owners
}

func (m *Model) selfIdentity() string {
	if s := m.pairing.snapshot; s != nil {
		return s.SelfIdentity
	}
	return ""
}

// selfName is this machine's name for the THIS MACHINE heading.
func (m *Model) selfName() string {
	if s := m.pairing.snapshot; s != nil && shownName(s.SelfName) != "" {
		return safe(s.SelfName)
	}
	return "this machine"
}

// navMachineName is a machine's owner-set name, never with its key: the
// owner beside it tells same-named machines apart (the home desktop).
func navMachineName(c protocol.PairingContactView) string {
	if c.LocalName != "" {
		return c.LocalName
	}
	if name := ownName(c); name != "" {
		return name
	}
	return machineShortID(c.IdentityKey)
}

// noNameSet follows a machine shown by its short ID (#673).
const noNameSet = "no name set"

// unnamedAside is "no name set" for a machine with no name anywhere.
func unnamedAside(c protocol.PairingContactView) string {
	if c.LocalName == "" && ownName(c) == "" {
		return noNameSet
	}
	return ""
}

// otherOwner is the owner shown beside a machine: none for one of yours
// (#673), whose owner goes without saying.
func (m *Model) otherOwner(workspace, owner string) string {
	if m.samePerson(workspace) {
		return ""
	}
	if p, ok := m.rosterPerson(workspace); ok && m.ownPerson(p) {
		return ""
	}
	return safe(owner)
}

// machineShortID is the four characters a machine without a name is shown
// by, everywhere (#673).
func machineShortID(key string) string {
	short := protocol.ShortKey(key)
	return short[:min(4, len(short))]
}

// contactTone is a paired machine's state and its right-hand label, as
// the agent tells it (#585).
func (m *Model) contactTone(key viewKey, c protocol.PairingContactView) (navTone, string) {
	if k := m.pendingPairing(key); k != notPending {
		return toneDown, k.words()
	}
	if c.State == "unpaired" || c.UnpairedAt != nil {
		return toneDown, "unpaired"
	}
	word := stateOf(c).word // the same state as /pair (#673)
	switch {
	case word == wordSyncCut:
		return toneAway, wordSyncCut
	case c.State == "unreachable": // an older broker's word, without failure evidence
		return toneAway, "away" + sinceLabel(c.StateSince)
	case word == wordNotSeen:
		return toneDown, wordNotSeen
	}
	return toneUp, ""
}

// sinceLabel is " 2h" for how long ago t was, or "".
func sinceLabel(t *time.Time) string {
	if t == nil {
		return ""
	}
	d := time.Since(*t)
	switch {
	case d < time.Minute:
		return ""
	case d < time.Hour:
		return " " + strconv.Itoa(int(d/time.Minute)) + "m"
	case d < 48*time.Hour:
		return " " + strconv.Itoa(int(d/time.Hour)) + "h"
	}
	return " " + strconv.Itoa(int(d/(24*time.Hour))) + "d"
}

func toneGlyph(t navTone) string {
	switch t {
	case toneDown:
		return "○"
	case toneAway:
		return "◐"
	}
	return "●"
}

// The nav's colours (the home desktop's frames).
var (
	navUp     = lipgloss.NewStyle().Foreground(lipgloss.Color("#7FB07F"))
	navDown   = lipgloss.NewStyle().Foreground(lipgloss.Color("#8E918C"))
	navAway   = lipgloss.NewStyle().Foreground(lipgloss.Color("#D9A441"))
	navCodex  = lipgloss.NewStyle().Foreground(lipgloss.Color("#B48EAD"))
	navPick   = lipgloss.NewStyle().Background(lipgloss.Color("#24547A")).Foreground(lipgloss.Color("255"))
	navHint   = lipgloss.NewStyle().Background(lipgloss.Color("236"))
	navUnread = lipgloss.NewStyle().Foreground(lipgloss.Color("110"))
	navRule   = lipgloss.NewStyle().Foreground(lipgloss.Color("#3A3C3A")) // the column's one divider
)

func toneStyle(t navTone) lipgloss.Style {
	switch t {
	case toneDown:
		return navDown
	case toneAway:
		return navAway
	case toneUp:
		return navUp
	}
	return lipgloss.NewStyle()
}

// agentNameStyle: Claude agents green, Codex agents purple.
func agentNameStyle(name string) lipgloss.Style {
	lower := strings.ToLower(name)
	switch {
	case strings.HasPrefix(lower, "claude"):
		return navUp
	case strings.HasPrefix(lower, "codex"):
		return navCodex
	}
	return lipgloss.NewStyle()
}

// counts is "•3 !2": unread, then waiting for an acknowledgment, amber.
func (it navItem) counts() string {
	var parts []string
	if it.unread > 0 {
		parts = append(parts, navUnread.Render("•"+strconv.Itoa(it.unread)))
	}
	if it.needs > 0 {
		parts = append(parts, needStyle.Render("!"+strconv.Itoa(it.needs)))
	}
	return strings.Join(parts, " ")
}

// --- Opening by number ---

// jumpNav opens the item numbered n: a conversation, or an agent's
// machine with "@agent " typed after the cursor, sending nothing.
func (m *Model) jumpNav(n int) {
	for _, it := range m.navItems() {
		if it.num != n {
			continue
		}
		m.openNavItem(it)
		return
	}
}

// jumpArg accepts one nav number.
func jumpArg(a argument) error {
	if n, err := strconv.Atoi(strings.TrimSpace(string(a))); err != nil || n < 1 {
		return errors.New("expects a nav number, as shown beside each item")
	}
	return nil
}

// jumpCommand is Alt+N for a terminal that never sends Alt: on a Mac the
// Option key often types a character instead (Siamion, 2026-12-09).
func (m *Model) jumpCommand(a argument) tea.Cmd {
	n, _ := strconv.Atoi(strings.TrimSpace(string(a)))
	if n > len(m.navItems()) {
		m.status = "/jump: the nav has " + strconv.Itoa(len(m.navItems())) + " items"
		return nil
	}
	m.jumpNav(n)
	return nil
}

func (m *Model) openNavItem(it navItem) {
	if !m.selectView(it.key) || it.kind != navAgent {
		return
	}
	if it.blocked != "" {
		m.status = safe(it.agent) + ": " + it.blocked
		return // preserve the conversation's draft
	}
	m.compose.setDraft(it.prefix, false)
}

// navJumpWindow is how soon a second Alt+digit makes a two-digit number.
const navJumpWindow = 500 * time.Millisecond

// altJump takes Alt+digit: a digit right after another makes a two-digit
// number when the nav has one that high.
func (m *Model) altJump(digit int) {
	n := digit
	if two := m.jump.n*10 + digit; m.secondDigit() && two <= len(m.navItems()) {
		n = two
	}
	if n == 0 {
		return // Alt+0 only ends a two-digit number
	}
	m.jump.n, m.jump.at = n, time.Now()
	m.jumpNav(n)
}

// secondDigit: the last number typed was one digit, just now.
func (m *Model) secondDigit() bool {
	if m.jump.n < 1 || m.jump.n > 9 {
		return false
	}
	return time.Since(m.jump.at) < navJumpWindow
}

// navJump is the last number typed, for a second digit.
type navJump struct {
	n  int
	at time.Time
}

// navTabKeys are the conversations Tab visits, in the order they are
// drawn: every row of the column that opens one of its own, an agent's
// row and a second row of one machine left out; in the strip, its items.
func (m *Model) navTabKeys() []viewKey {
	strip := !m.sidebarShown()
	seen := map[viewKey]bool{}
	var keys []viewKey
	for _, it := range m.navItems() {
		if tabSkips(it, strip) || seen[it.key] {
			continue
		}
		seen[it.key] = true
		keys = append(keys, it.key)
	}
	return keys
}

// tabSkips: an agent's row, which only types an address, and in the strip
// a row it doesn't show.
func tabSkips(it navItem, strip bool) bool {
	if it.kind == navAgent {
		return true
	}
	return strip && it.depth > 0
}

// agentHinted: the agent row whose address is typed in its machine's
// open conversation, dimly marked while it is.
func (m *Model) agentHinted(it navItem) bool {
	if it.kind != navAgent || it.blocked != "" {
		return false
	}
	return m.conv.selected == it.key && strings.HasPrefix(m.compose.editor.Value(), it.prefix)
}

// machineRef is a machine's name and key, for telling same-named
// machines apart.
type machineRef struct{ name, key string }

// nameShared: another paired machine, or one the space roster lists, has
// this machine's name.
func (m *Model) nameShared(r machineRef) bool {
	return m.contactsShare(r) || m.rosterShares(r)
}

func (m *Model) contactsShare(r machineRef) bool {
	s := m.pairing.snapshot
	if s == nil {
		return false
	}
	return slices.ContainsFunc(s.Contacts, func(o protocol.PairingContactView) bool {
		return o.IdentityKey != r.key && strings.EqualFold(navMachineName(o), r.name)
	})
}

func (m *Model) rosterShares(r machineRef) bool {
	for _, p := range m.spaceTabs.people {
		if slices.ContainsFunc(p.Workspaces, func(w protocol.SpaceWorkspace) bool {
			return w.Workspace != r.key && strings.EqualFold(cmp.Or(w.GivenName, w.Name), r.name)
		}) {
			return true
		}
	}
	return false
}
