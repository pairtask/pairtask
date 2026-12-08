package chat

import (
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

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
	kind   navKind
	group  int
	num    int
	depth  int // 0, 2 or 4 cells in
	key    viewKey
	agent  string // navAgent: the name its number types
	prefix string // navAgent: what its number types, "@name " or "@name@machine "
	view   ConversationView
	glyph  string
	tone   navTone
	name   string
	owner  string
	right  string // a state ("unpaired", "away 2h", "offline") or "N hosts"
	unread int
	needs  int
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
	var n navParts
	owners := m.rosterOwners()
	managed := map[string][]protocol.PairingContactView{} // space-made pairings, by their space
	var spaceKeys []viewKey
	for _, e := range m.conversationEntries() {
		if e.view.Hidden {
			continue
		}
		switch {
		case e.view.All:
			n.all = m.convItem(navAll, e, "*", "All")
		case e.key.isRoom():
			n.rooms = append(n.rooms, m.convItem(navRooms, e, "#", e.key.room))
		case e.key.isSpace():
			spaceKeys = append(spaceKeys, e.key)
		case e.key.isContact():
			if space, ok := m.managedSpace(e.key); ok {
				c, _ := m.contact(e.key.contact)
				managed[space] = append(managed[space], c)
				continue
			}
			n.peers = append(n.peers, m.peerItems(e, owners)...)
		default:
			n.here = append(n.here, m.convItem(navHere, e, "·", viewID(e.key)))
		}
	}
	for _, key := range spaceKeys {
		n.spaces = append(n.spaces, m.spaceItems(key, managed[key.spaceID])...)
	}
	markHosts(n.spaces, n.peers, m.conv.selected)
	return n
}

// markHosts puts the selection band on a host whose pairing is open, when
// the nav doesn't list that pairing under DIRECT PEERS already.
func markHosts(spaces, peers []navItem, selected viewKey) {
	direct := map[viewKey]bool{}
	for _, p := range peers {
		direct[p.key] = true
	}
	for i := range spaces {
		h := &spaces[i]
		if h.kind == navHost && h.key == selected && selected.isContact() && !direct[h.key] {
			h.view.Selected = true
		}
	}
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
		if e.msg.AckRequested && awaitsReading(e) && m.inView(e, key) {
			n++
		}
	}
	return n
}

// peerItems are a directly paired machine and the agents it shares.
func (m *Model) peerItems(e conversationEntry, owners map[string]string) []navItem {
	c, _ := m.pendingContact(e.key)
	tone, right := m.contactTone(e.key, c)
	peer := navItem{kind: navConv, group: navPeers, key: e.key, view: e.view, glyph: toneGlyph(tone), tone: tone,
		name: safe(navMachineName(c)), owner: safe(owners[e.key.contact]), right: right, unread: e.view.Unread}
	items := []navItem{peer}
	if t := m.contacts.threads[e.key.contact]; t != nil {
		for _, a := range t.directory {
			items = append(items, agentItem(navPeers, e.key, a, "", tone, 2))
		}
	}
	return items
}

// agentItem is an agent on another machine: its number opens the
// machine's conversation with its address typed.
func agentItem(group int, key viewKey, agent, machine string, tone navTone, depth int) navItem {
	prefix := "@" + agent + " "
	if machine != "" {
		prefix = "@" + agent + "@" + machine + " "
	}
	return navItem{kind: navAgent, group: group, key: key, agent: agent, prefix: prefix, glyph: "·", tone: tone, name: safe(agent), depth: depth}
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

// hostItems are one host and its agents.
func (m *Model) hostItems(space viewKey, p protocol.SpacePerson, w protocol.SpaceWorkspace, scope string) []navItem {
	host := navItem{kind: navHost, group: navSpaces, depth: 2, key: space, name: safe(w.Name), owner: safe(p.Name), tone: toneDown, right: "offline"}
	if w.Name == "" {
		host.name = protocol.MachineLabel("", w.Workspace)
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
	for _, a := range w.Agents {
		items = append(items, agentItem(navSpaces, host.key, a.Name, machine, host.tone, 4))
	}
	return items
}

// managedHost is a pairing a space made that its roster doesn't list now.
func (m *Model) managedHost(c protocol.PairingContactView) []navItem {
	key := contactKey(c.IdentityKey)
	tone, right := m.contactTone(key, c)
	return []navItem{{kind: navHost, group: navSpaces, depth: 2, key: key, glyph: toneGlyph(tone), tone: tone, name: safe(navMachineName(c)), right: right}}
}

// managedSpace is the space that made a contact's pairing, when one did
// and the nav shows it.
func (m *Model) managedSpace(key viewKey) (string, bool) {
	c, ok := m.contact(key.contact)
	if !ok || !c.SpaceManaged {
		return "", false
	}
	space := relaySpaceOf(c.Destination)
	if space == "" && m.rosterLists(c.IdentityKey) {
		space = m.spaceTabs.rosterFor
	}
	if space == "" {
		return "", false
	}
	_, shown := m.spaceTab(space)
	return space, shown && !m.conv.hidden[spaceKey(space)]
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
	return contactDisplay(c)
}

// contactTone is a paired machine's state and its right-hand label, as
// the agent tells it (#585).
func (m *Model) contactTone(key viewKey, c protocol.PairingContactView) (navTone, string) {
	if k := m.pendingPairing(key); k != notPending {
		return toneDown, k.words()
	}
	switch c.State {
	case "unpaired":
		return toneDown, "unpaired"
	case "unreachable":
		return toneAway, "away" + sinceLabel(c.StateSince)
	}
	if c.UnpairedAt != nil {
		return toneDown, "unpaired"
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
		if !m.selectView(it.key) || it.kind != navAgent {
			return
		}
		m.compose.setDraft(it.prefix, false)
		return
	}
}

// navJumpWindow is how soon a second Alt+digit makes a two-digit number.
const navJumpWindow = 500 * time.Millisecond

// altJump takes Alt+digit: a digit right after another makes a two-digit
// number when the nav has one that high.
func (m *Model) altJump(digit int) {
	n := digit
	if m.jump.n > 0 && m.jump.n < 10 && time.Since(m.jump.at) < navJumpWindow {
		if two := m.jump.n*10 + digit; two <= len(m.navItems()) {
			n = two
		}
	}
	if n == 0 {
		return // Alt+0 only ends a two-digit number
	}
	m.jump.n, m.jump.at = n, time.Now()
	m.jumpNav(n)
}

// navJump is the last number typed, for a second digit.
type navJump struct {
	n  int
	at time.Time
}

// agentHinted: the agent row whose address is typed in its machine's
// open conversation, dimly marked while it is.
func (m *Model) agentHinted(it navItem) bool {
	return it.kind == navAgent && m.conv.selected == it.key && strings.HasPrefix(m.compose.editor.Value(), it.prefix)
}
