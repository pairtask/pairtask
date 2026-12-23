package chat

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/pairtask/pairtask/internal/protocol"
)

// ConversationAll names the common chat in the state view and in /chat. In
// the model the common chat is the empty key.
const ConversationAll = "all"

// savedViewsMax bounds the saved conversation state, All included; the live
// directory of agents is not bounded here.
const savedViewsMax = 64

// SourceConversation is the audience a 1:1 view gives a draft by itself.
const SourceConversation = "conversation"

// viewKey names a conversation: the common chat (allKey), a 1:1 with an
// agent, or a group by its canonical members. The kinds are separate fields,
// so an agent literally named like a group, "group:x" or "all", stays a 1:1.
type viewKey struct {
	agentID string // a 1:1; empty otherwise
	members string // a group: its sorted, unique member IDs as JSON; empty otherwise
	room    string // a room (#153); empty otherwise
	contact string // a paired workspace's identity fingerprint (#178); empty otherwise
	spaceID string // a pinned Pairbook space; empty otherwise
	// A room on a paired machine (#663) is contact and room, in the
	// membership it was opened in: that pairing and generation. A tab of
	// an ended membership keeps its draft, and never posts.
	hostEpoch  int64
	hostGen    uint64
	agentsOnly bool // informational hosted room; never a personal membership
}

var allKey = viewKey{}

func agentKey(id string) viewKey { return viewKey{agentID: id} }

// groupKey is the conversation of a member set, in any order and with repeats.
func groupKey(ids []string) viewKey {
	members, _ := json.Marshal(canonicalGroup(ids))
	return viewKey{members: string(members)}
}

func canonicalGroup(ids []string) []string {
	members := slices.Clone(ids)
	slices.Sort(members)
	return slices.Compact(members)
}

func (k viewKey) common() bool { return k == allKey }

func (k viewKey) isGroup() bool { return k.members != "" }

// agent is a 1:1's agent ID, empty for All and for groups.
func (k viewKey) agent() string { return k.agentID }

// group is a group's members, nil otherwise.
func (k viewKey) group() []string {
	if !k.isGroup() {
		return nil
	}
	var members []string
	_ = json.Unmarshal([]byte(k.members), &members)
	return members
}

// label is how a conversation is named on screen.
func (k viewKey) label() string {
	switch {
	case k.common():
		return "All"
	case k.isRoom():
		return "#" + safe(k.room)
	case k.isHosted():
		return hostedLabel(k)
	case k.isContact():
		return contactLabel(k.contact)
	case k.isSpace():
		return "Team space " + safe(shortID(k.spaceID))
	case k.isGroup():
		names := k.group()
		for i, id := range names {
			names[i] = safe(id)
		}
		return strings.Join(names, ", ")
	}
	return safe(k.agentID)
}

// view is one conversation's saved state: where it was scrolled, what it
// hides and searches for, and its own draft with the draft's reply target
// and explicit audience. The selected conversation's state lives in the
// model's fields; it is saved here when another one is selected.
type view struct {
	port    viewport
	cutoff  uint64
	find    string
	found   uint64
	compose composer
	used    int // selection order, for eviction
}

// conversations is the directory of agents and groups by first appearance,
// the selected conversation, the saved views and the hidden ones.
type conversations struct {
	order    []viewKey // agents and groups by first appearance in this session
	selected viewKey
	saved    map[viewKey]*view
	hidden   map[viewKey]bool // closed with /close; UI only, reopened by traffic or /chat
	forgot   map[viewKey]bool // hidden with /forget: traffic doesn't reopen them, /chat does
	uses     int
}

// ConversationView is one entry of the conversation bar. ID is the raw agent
// ID and empty for the common chat, which All marks, so an agent literally
// named "all" is never confused with it.
type ConversationView struct {
	ID       string   // the agent ID of a 1:1; the member names of a group; empty for All
	Group    []string // a group's sorted members; nil for All and 1:1s
	All      bool
	Hidden   bool // closed with /close; not shown in the bar
	Position int  // bar position; 0 while hidden
	Unread   int
	Selected bool
	Draft    bool
	// Contact is a paired workspace's full identity fingerprint, set only
	// for its conversation.
	Contact string
	// Label is what the bar shows when it isn't the ID: a contact's name,
	// address or short key.
	Label string
	// Pending: a pairing not confirmed on both sides yet (#557), shown
	// dimmed after the live tabs.
	Pending bool
}

// refreshDirectory keeps the directory in step with presence and the loaded
// timeline: conversations that vanished from both leave it, new ones append,
// and the selected one stays while selected. Positions are displayed order,
// so they move only when a conversation leaves.
func (m *Model) refreshDirectory() {
	live := m.liveViews()
	m.conv.order = pruneOrder(m.conv.order, live)
	m.conv.order = m.pendingLast(appendUnseen(m.conv.order, live))

}

// pruneOrder keeps the directory entries that are still live.
func pruneOrder(order []viewKey, live keySet) []viewKey {
	kept := order[:0]
	for _, key := range order {
		if live.has[key] {
			kept = append(kept, key)
		}
	}
	return kept
}

// appendUnseen adds live conversations the directory doesn't list yet, in
// order of first appearance.
func appendUnseen(order []viewKey, live keySet) []viewKey {
	for _, key := range live.seen {
		if !slices.Contains(order, key) {
			order = append(order, key)
		}
	}
	return order
}

// keySet is an ordered set of conversations.
type keySet struct {
	has  map[viewKey]bool
	seen []viewKey
}

func (s *keySet) add(key viewKey) {
	if nameless(key) || s.has[key] {
		return
	}
	s.has[key] = true
	s.seen = append(s.seen, key)
}

func (s *keySet) addAll(keys []viewKey) {
	for _, key := range keys {
		s.add(key)
	}
}

// nameless keys never get a conversation of their own: All, and 1:1s with a
// reserved ID.
func nameless(key viewKey) bool {
	return key.oneToOne() && reservedID(key.agentID)
}

// oneToOne reports All or a 1:1: no group, room or contact.
func (k viewKey) oneToOne() bool { return k.members+k.room+k.contact+k.spaceID == "" }

// reservedID is an ID that never names a conversation.
func reservedID(id string) bool {
	return id == "" || id == protocol.OperatorID || id == protocol.Broadcast
}

// liveViews are the conversations the directory lists: in the loaded
// timeline (a sender of public messages too, with an empty 1:1), in presence, selected, or holding a protected view, in that order
// of first appearance. A view with an unsent draft or a reply binding stays
// reachable even when nothing else lists it.
func (m *Model) liveViews() keySet {
	live := keySet{has: map[viewKey]bool{}}
	for _, e := range m.timeline.order {
		live.addAll(entryViews(e))
		live.addAll(senderView(e))
	}
	for _, a := range m.agents.list {
		live.add(agentKey(a.AgentID))
	}
	for _, r := range m.rooms {
		live.add(roomKey(r.ID))
	}
	live.addAll(m.contactViews())
	live.addAll(m.hostedViews())
	live.addAll(m.requestViews())
	live.addAll(m.spaceViews())
	if m.keepSelectionListed() {
		live.add(m.conv.selected)
	}
	live.addAll(m.protectedViews())
	return live
}

// protectedViews are the saved views holding a draft or a reply binding.
func (m *Model) protectedViews() []viewKey {
	var keys []viewKey
	for key, v := range m.conv.saved {
		if v.protected() {
			keys = append(keys, key)
		}
	}
	slices.SortFunc(keys, func(a, b viewKey) int {
		return strings.Compare(a.agentID+"\x00"+a.members+"\x00"+a.contact, b.agentID+"\x00"+b.members+"\x00"+b.contact)
	})
	return keys
}

// senderView is a received entry's sender's 1:1, which stays reachable even
// when the entry itself is public and so belongs to All alone.
func senderView(e *entry) []viewKey {
	if e.direction != "received" || cameFrom(e.msg) != nil {
		return nil // an agent on another machine is no conversation of this one's (the design review)
	}
	return []viewKey{agentKey(e.msg.From)}
}

// entryViews lists the conversation an entry belongs to besides All. Only
// private traffic has one: a direct message is in the agent's 1:1, a group
// send in its group's conversation. Public "*" traffic, either way, is in All
// alone. A group is known only from the broker's member list, never from the
// to field.
func entryViews(e *entry) []viewKey {
	switch {
	case e.msg.To == protocol.Broadcast:
		return roomEntryViews(e)
	case e.direction == "received":
		return []viewKey{agentKey(e.msg.From)}
	case len(canonicalGroup(e.msg.Group)) == 1:
		return []viewKey{agentKey(e.msg.Group[0])} // a group of one is a direct message
	case len(e.msg.Group) > 0:
		return []viewKey{groupKey(e.msg.Group)}
	case e.msg.To != "":
		return []viewKey{agentKey(e.msg.To)}
	}
	return nil
}

// inView reports whether an entry belongs to a conversation: All holds
// everything; any other conversation holds only its own private traffic.
func (m *Model) inView(e *entry, key viewKey) bool {
	return key.common() || slices.Contains(entryViews(e), key)
}

// selectView switches to a conversation, saving the current one. A new view
// is allocated only when opened; beyond the bound, an unselected view with
// no draft and no reply binding is evicted, and when none is, the switch is
// refused and nothing changes.
func (m *Model) selectView(key viewKey) bool {
	delete(m.conv.hidden, key) // selecting a conversation always shows it
	delete(m.conv.forgot, key)
	if key == m.conv.selected {
		return true
	}
	m.leaveNav(key)
	m.cancelLookup() // a review being looked up is for where the operator was
	target := m.conv.saved[key]
	if target == nil && !m.openable(key) {
		return false
	}
	m.conv.uses++
	m.dropSpaceAction() // a space's result or /leave preview stays with its tab
	m.conv.saved[m.conv.selected] = &view{port: m.view, cutoff: m.cutoff, find: m.find, found: m.found, compose: m.compose, used: m.conv.uses}
	m.conv.selected = key
	m.contacts.opened = key.contact
	if t := m.contacts.threads[key.contact]; key.isContact() && t != nil {
		t.failed = false // reopening a contact tab retries a failed read
	}
	if target == nil {
		target = &view{port: viewport{following: true}, compose: m.freshComposer()}
	}
	delete(m.conv.saved, key)
	m.view, m.cutoff, m.find, m.found, m.compose = target.port, target.cutoff, target.find, target.found, target.compose
	m.compose.picker = nil
	m.recalling = nil   // recall is a mode of the draft being edited
	m.history.run = nil // a filtered older-history run belongs to the view that started it
	m.markShown()
	return true
}

// openable reports whether a conversation without saved state may be
// opened: its agent is in the directory and a view slot is free.
func (m *Model) openable(key viewKey) bool {
	if m.unlisted(key) {
		m.status = "no conversation with " + key.label()
		return false
	}
	if !m.allocateView() {
		m.status = "conversation state limit reached; send or clear a saved draft first"
		return false
	}
	return true
}

// unlisted is a 1:1 the directory doesn't know; All, groups and rooms are
// always openable, so a room past the bounded room list stays reachable.
func (m *Model) unlisted(key viewKey) bool {
	if key.agentID == "" {
		return false // All, a group or a room
	}
	return !slices.Contains(m.conv.order, key)
}

// allocateView makes room for one more saved view.
func (m *Model) allocateView() bool {
	if len(m.conv.saved)+1 < savedViewsMax { // +1: the selected view counts
		return true
	}
	victim, best, found := allKey, 0, false
	for key, v := range m.conv.saved {
		if key.common() || v.protected() {
			continue // All is permanent; a draft or reply binding is never discarded
		}
		if !found || v.used < best {
			victim, best, found = key, v.used, true
		}
	}
	if !found {
		return false
	}
	delete(m.conv.saved, victim)
	return true
}

// protected views are never evicted: a nonempty draft or a reply binding.
func (v *view) protected() bool {
	return !v.compose.draftEmpty() || v.compose.reply != nil || v.compose.to != nil || strings.TrimSpace(v.compose.private.parked) != ""
}

// freshComposer is a new draft sized to the window, with the view's placeholder.
func (m *Model) freshComposer() composer {
	c := newComposer()
	c.setWidth(m.editorWidth())
	c.editor.Placeholder = besideCursor(m.placeholder())
	return c
}

func (m *Model) placeholder() string {
	if m.conv.selected.agentsOnly {
		return "Agents only · /rooms to see your rooms"
	}
	if m.conv.selected.common() {
		return "Message everyone · @ for one agent" // §7: the footer has the commands
	}
	if m.conv.selected.isSpace() {
		return "Message agents in this space · @ to pick one"
	}
	if p := m.pendingPairing(m.conv.selected); m.conv.selected.isContact() && p != notPending {
		return pendingPlaceholder(p)
	}
	if key := m.conv.selected; key.isContact() {
		return m.contactPlaceholder(key)
	}
	if m.conv.selected.isRoom() {
		return "Message " + m.conv.selected.label() + " · @ to mention an agent" // it goes to the room either way
	}
	return "Message " + m.conv.selected.label()
}

// besideCursor is an empty draft's placeholder as the editor takes it:
// the cursor block on an empty cell, a space, then the whole text, so the
// block never hides its first letter (the chat design of 2026-12-23, §3b:
// it read "essage #pairtask-dev"). The editor puts its cursor on the
// placeholder's first character and trims spaces, so the cell is held by
// cursorSeat, which the composer draws as a space.
func besideCursor(text string) string { return cursorSeat + " " + text }

// cursorSeat stands under the cursor of an empty draft; it never reaches
// the screen.
const cursorSeat = "\u2800"

// contactPlaceholder names whoever a plain message in a machine's tab
// reaches, as its to line does (§7): everyone there, or their operator.
func (m *Model) contactPlaceholder(key viewKey) string {
	name := safe(m.contactLabelOf(key))
	if m.everyoneThere(key) {
		return "Message " + name + " · @ to mention an agent" // everyone there gets it either way
	}
	return "Message " + name + "'s operator · @ for one agent"
}

// everyoneThere: a plain message in a machine's tab goes to everyone on
// it, their operator and the agents they share.
func (m *Model) everyoneThere(key viewKey) bool {
	if !m.everyoneAvailable() {
		return false
	}
	t := m.contacts.threads[key.contact]
	return t != nil && len(t.directory) > 0
}

// savedDraft reports whether a conversation holds an unsent draft or a reply
// binding, selected or saved.
func (m *Model) savedDraft(key viewKey) bool {
	if key == m.conv.selected {
		return m.compose.protectedDraft()
	}
	if v := m.conv.saved[key]; v != nil {
		return v.protected()
	}
	return false
}

func (c *composer) protectedDraft() bool {
	return !c.draftEmpty() || c.reply != nil || c.to != nil
}

// cycleView moves the selection down (or up) the nav as it is drawn: the
// column's conversations top to bottom, or the strip's items in its order
// (Siamion, 2026-12-09: Tab followed the old bar order across the column).
func (m *Model) cycleView(step int) {
	keys := m.navTabKeys()
	i := max(0, slices.Index(keys, m.conv.selected))
	m.selectView(keys[(i+step+len(keys))%len(keys)])
}

// unreadIn counts the unread entries a conversation holds; for All that is
// every unread entry, counted once.
func (m *Model) unreadIn(key viewKey) int {
	n := 0
	for _, e := range m.timeline.order {
		if e.unread && m.inView(e, key) {
			n++
		}
	}
	return n
}

// markShown clears the unread flag of every entry with a line in the
// window on screen, following the bottom or scrolled up to it. Entries
// outside the window or hidden by /clear stay unread.
func (m *Model) markShown() {
	if !m.readable() {
		return // nothing to clear: no transcript to build
	}
	lines := m.transcript()
	height := m.layout().transcript
	start := m.top(lines, height)
	for _, l := range lines[start:min(len(lines), start+height)] {
		if e := m.timeline.entries[l.id]; e != nil {
			e.unread = false
		}
	}
}

// readable: the transcript shows, has something unread, and no Go to
// covers it.
func (m *Model) readable() bool {
	if m.goToCovers() {
		return false
	}
	return m.transcriptVisible() && m.anyUnread()
}

// anyUnread reports an unread entry anywhere, without building lines.
func (m *Model) anyUnread() bool {
	for _, e := range m.timeline.order {
		if e.unread {
			return true
		}
	}
	return false
}

// markAcknowledged records the operator's acknowledgment of e: it is read,
// so it no longer counts as unread in any conversation.
func markAcknowledged(e *entry) {
	e.operatorStage = protocol.StageAgentAcknowledged
	e.unread = false
}

// transcriptVisible reports whether transcript rows are on screen at all: not
// on a too-small terminal, not behind a panel, and only with rows to show.
func (m *Model) transcriptVisible() bool {
	if m.tooSmall() || m.panel != nil {
		return false
	}
	return m.layout().transcript > 0
}
