package chat

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A ⇄ tab like All (#663 step C): where the broker takes messages to
// everyone, a draft goes to the other workspace's operator and every agent
// it shares, together; tags only say who should answer, and stay in the
// text. "🔒 Message … privately", first in the @ picker, turns the tab's
// draft private: to their operator alone, with a draft of its own, so the
// shared draft and the private one never trade text. Esc, or the picker's
// "back to everyone", returns to the shared draft. A private message shows
// in the feed as an orange card.

// The picker rows that switch the draft, never tags: a NUL can't start one.
const (
	pickPrivate  = "\x00private"
	pickEveryone = "\x00everyone"
)

var (
	cardHead     = lipgloss.NewStyle().Bold(true)
	privateEdge  = lipgloss.NewStyle().Foreground(lipgloss.Color("208"))
	privateTitle = lipgloss.NewStyle().Foreground(lipgloss.Color("208")).Bold(true)
)

// privateDraft is a ⇄ tab's private mode: on while the composer holds the
// private draft, and the draft not shown, the shared one while on and the
// private one while off. It lives in the tab's composer, so each tab keeps
// its own.
type privateDraft struct {
	on     bool
	parked string
	slot   draftSlot // what the parked draft was begun under
}

// everyoneAvailable: the broker sends one ⇄ message to the operator and
// agents there together. Without it a tab keeps its older rule, as a
// broker that predates it would read the operator flag as nothing.
func (m *Model) everyoneAvailable() bool {
	return m.session.HasCapability(protocol.CapabilityContactEveryone)
}

// machineTab: k is a machine's ⇄ tab, never a room on that machine, whose
// posts go to the room (#663).
func (k viewKey) machineTab() bool { return k.isContact() && !k.isHosted() }

// privateOn: the open ⇄ tab's draft is private.
func (m *Model) privateOn() bool {
	return m.conv.selected.machineTab() && m.compose.private.on
}

// modeRows are the picker rows that switch a ⇄ tab's draft, offered while
// the typed word could still be @operator: going private from the shared
// draft, back from the private one.
func (m *Model) modeRows(q pickQuery) []string {
	if !m.offersModes(q) {
		return nil
	}
	switch {
	case m.compose.private.on:
		return []string{pickEveryone}
	case m.compose.slot.legacy:
		return []string{pickEveryone, pickPrivate} // the operator picks who a draft from before goes to
	}
	return []string{pickPrivate}
}

// offersModes: the open tab is a machine's ⇄ tab on a broker that sends
// to everyone, and the typed word could still be @operator.
func (m *Model) offersModes(q pickQuery) bool {
	if !m.everyoneAvailable() {
		return false
	}
	return m.conv.selected.machineTab() && strings.HasPrefix(protocol.OperatorID, q.fragment)
}

// modeLabel is a switching row as the picker shows it, or "".
func (m *Model) modeLabel(item string) string {
	ws := safe(m.contactLabelOf(m.conv.selected))
	switch item {
	case pickPrivate:
		return "  " + privateTitle.Render("🔒 Message their operator privately") + mutedStyle.Render("  "+ws+" only, no agents")
	case pickEveryone:
		if !m.compose.private.on {
			return "  ↩ Send this to everyone on " + ws + mutedStyle.Render("  their operator and agents")
		}
		return "  ↩ Back to everyone on " + ws + mutedStyle.Render("  the private draft is kept")
	}
	return ""
}

// completeMode switches the draft when a switching row was picked: the
// typed @word goes, the rest stays with the draft it was written in.
func (m *Model) completeMode(id string) bool {
	if id != pickPrivate && id != pickEveryone {
		return false
	}
	c := &m.compose
	if edit, ok := c.mentionAtCursor(); ok {
		c.replaceMention(edit, "")
	}
	if id == pickEveryone && !c.private.on {
		c.slot.legacy = false // picked: it goes to everyone
		m.status = "this draft goes to everyone there"
		return true
	}
	m.switchDraft(id == pickPrivate)
	return true
}

// switchDraft shows the private draft or the shared one, parking the
// other: the text never moves between them.
func (m *Model) switchDraft(private bool) {
	c := &m.compose
	if c.private.on == private {
		return
	}
	shown, slot := c.editor.Value(), c.slot
	c.editor.SetValue(c.private.parked)
	c.editor.CursorEnd()
	c.slot = c.private.slot
	c.private = privateDraft{on: private, parked: shown, slot: slot}
	if private {
		m.status = "private: only their operator gets it · Esc: back to everyone"
	} else {
		m.status = "back to everyone · the private draft is kept"
	}
	m.afterEdit()
}

// leavePrivate is Esc in a private draft: back to the shared one.
func (m *Model) leavePrivate() bool {
	if !m.privateOn() {
		return false
	}
	m.switchDraft(false)
	return true
}

// everyoneAddress is what a shared ⇄ draft sends: to their operator and
// every agent they share, the text as written, tags and all; any tag here
// still copies it to that agent here. With nothing shared it goes to their
// operator alone. problem says why it is held: the shares aren't known,
// or they changed since the draft was written.
func (m *Model) everyoneAddress(key viewKey) (address, string) {
	draft := m.compose.editor.Value()
	t := m.contacts.threads[key.contact]
	ws := safe(m.contactLabelOf(key))
	if t == nil || !t.dirKnown {
		return address{}, "waiting to hear what " + ws + " shares; the draft is kept"
	}
	tags := m.resolveAddress(contactAddress(draft))
	a := address{text: draft, here: tags.here, operatorHere: tags.operatorHere, to: slices.Sorted(slices.Values(t.directory))}
	switch {
	case a.homeTagged() && !m.pairedMentions():
		return a, "tagging your agents or operator in a ⇄ tab is unsupported by this broker; upgrade it"
	case strings.TrimSpace(tags.text) == "" && strings.HasPrefix(strings.TrimSpace(draft), "@"):
		return a, "write the message after the @tags"
	}
	return a, ""
}

// audienceMoved says, once, that who a shared draft goes to changed since
// it was written: the first Enter after shows it, the next sends.
func (m *Model) audienceMoved(key viewKey) bool {
	t := m.contacts.threads[key.contact]
	if t == nil || !t.audienceMoved {
		return false
	}
	t.audienceMoved = false
	m.status = safe(m.contactLabelOf(key)) + " now shares " + agentNames(t.directory, "no agents") + "; check who gets it, then Enter again"
	return true
}

// takeDirectory takes what a contact shares now, noting whether it
// changed from what was known.
func (t *contactThread) takeDirectory(directory []string) {
	if t.dirKnown && !slices.Equal(t.directory, directory) {
		t.dirMoved = true
	}
	t.directory, t.dirKnown = directory, true
}

// heldIfMoved holds a shared draft written before what the contact shares
// changed, once, so nobody is added or dropped without the operator
// seeing it first (#663).
func (m *Model) heldIfMoved(key viewKey, t *contactThread) {
	if t.dirMoved && m.draftWaits(key) {
		t.audienceMoved = true
	}
	t.dirMoved = false
}

// draftWaits: contact's tab holds a shared draft, open or parked.
func (m *Model) draftWaits(key viewKey) bool {
	c := m.compose
	if m.conv.selected != key {
		saved := m.conv.saved[key]
		if saved == nil {
			return false
		}
		c = saved.compose
	}
	if c.private.on {
		return strings.TrimSpace(c.private.parked) != ""
	}
	return !c.draftEmpty()
}

// privateSegments is the hint over a private draft.
func (m *Model) privateSegments(key viewKey) []hintSegment {
	return []hintSegment{{privateTitle.Render("🔒 Private · their operator on " + safe(m.contactLabelOf(key)) + " only"), lipgloss.NewStyle()},
		{"  Esc: back to everyone", mutedStyle}}
}

// everyoneSegments is the hint over a shared draft: everyone it goes to,
// or why it is held.
func (m *Model) everyoneSegments(key viewKey) []hintSegment {
	a, problem := m.everyoneAddress(key)
	if problem != "" {
		return []hintSegment{{"✗ " + problem, blockedStyle}}
	}
	ws := safe(m.contactLabelOf(key))
	segs := []hintSegment{{"→ everyone on " + ws, everyoneStyle}, {" · their operator and " + agentNames(a.to, ""), mutedStyle}}
	if len(a.to) == 0 {
		segs = []hintSegment{{"→ " + ws + "'s operator", lipgloss.NewStyle()}, {" · they share no agents", mutedStyle}}
	}
	if t := m.contacts.threads[key.contact]; t != nil && t.audienceMoved {
		segs = append(segs, hintSegment{" · changed since you wrote", errStyle})
	}
	if a.homeTagged() {
		return append(segs, hintSegment{" · ", mutedStyle}, hintSegment{homeScope(a), everyoneStyle})
	}
	return segs
}

// privateRow: a message between the two operators alone, in either
// direction, where a ⇄ tab otherwise writes to everyone.
func (m *Model) privateRow(v protocol.ContactMessageView) bool {
	return m.everyoneAvailable() && v.From == "" && len(v.To) == 0 && !v.ToOperator && v.ReviewAsk == nil && v.Room == "" &&
		len(v.Here) == 0 && !v.OperatorHere
}

// privateCard frames a private message's lines as its card: an orange
// edge, the head as its title, and the time and state at its foot.
func (m *Model) privateCard(s contactSides, v protocol.ContactMessageView, inner []renderLine) []renderLine {
	who := "You → their operator @ " + safe(machineLabelOf(s.c))
	if v.Direction == "in" {
		who = "their operator @ " + safe(machineLabelOf(s.c)) + " → You"
	}
	head := privateEdge.Render("┌ ") + cardHead.Render("Private 🔒 · "+who) // only the bracket is orange
	if v.Direction == "in" {
		head += ackMark(v)
	}
	out := []renderLine{{text: head}}
	if ansi.StringWidth(head) > m.contactWidth() { // a narrow tab wraps the title, never cuts it
		out = wrappedRows(head, wrap(head, m.contactWidth()), flush)
	}
	for _, line := range inner {
		line.text = privateEdge.Render("│ ") + strings.TrimPrefix(line.text, string(body))
		out = append(out, line)
	}
	foot := v.CreatedAt.Local().Format("15:04")
	if v.Direction == "out" {
		foot += " · " + m.outboundState(v)
	}
	return append(out, m.cardFoot(foot)...)
}

// cardFoot is a private card's last line, "└ 15:04 · state", wrapped
// within the card's width rather than cut; its continuation keeps the edge's
// indent.
func (m *Model) cardFoot(foot string) []renderLine {
	text := privateEdge.Render("└ ") + mutedStyle.Render(foot)
	if ansi.StringWidth(text) <= m.contactWidth() {
		return []renderLine{{text: text}}
	}
	parts := styled(wrap(foot, m.contactWidth()-len(body)), mutedStyle)
	rows := wrappedRows(foot, parts, body)
	rows[0].text = privateEdge.Render("└ ") + strings.TrimPrefix(rows[0].text, string(body))
	return rows
}

// clearSentContactDraft clears the slot a settled send came from, if it still
// holds the text sent: the shown draft when the tab is in the same mode,
// else the parked one; the other slot is never touched.
func (m *Model) clearSentContactDraft(op *contactOp) {
	c := &m.compose
	if c.private.on == op.private {
		if c.editor.Value() == op.draft {
			c.resetDraft()
		}
		return
	}
	if c.private.parked == op.draft {
		c.private.parked, c.private.slot = "", draftSlot{}
	}
}

// draftSlot is what one of a ⇄ tab's drafts was begun under: the
// pairing with that workspace, and whether the broker then sent untagged
// text to their operator alone (legacy). Each draft keeps its own; an
// empty draft has none.
type draftSlot struct {
	epoch  int64
	legacy bool
	mixed  []bool // pasted runes in an otherwise typed draft, including while parked
}

// noteDraft keeps what the shown ⇄ draft was begun under, and moves a
// draft written for their operator alone to the private slot once the
// broker sends to everyone, before any edit can widen it.
func (m *Model) noteDraft() {
	c := &m.compose
	key := m.conv.selected
	switch {
	case !key.machineTab():
		return
	case c.draftEmpty():
		c.slot = draftSlot{}
		return
	case m.writesOperatorAlone():
		c.slot.legacy = true
	}
	if c.slot.epoch == 0 {
		c.slot.epoch = m.pairingEpoch(key)
	}
	m.settleLegacy()
}

// writesOperatorAlone: the shared draft goes to their operator alone, as
// before a broker sent to everyone.
func (m *Model) writesOperatorAlone() bool {
	return !m.compose.private.on && !m.everyoneAvailable()
}

// pairingEpoch is the contact's current pairing, 0 when unknown.
func (m *Model) pairingEpoch(key viewKey) int64 {
	c, _ := m.contact(key.contact)
	return c.PairingEpoch
}

// staleSlot: the shown draft was begun under another pairing.
func (m *Model) staleSlot(key viewKey) bool {
	begun := m.compose.slot.epoch
	if begun == 0 {
		return false
	}
	return begun != m.pairingEpoch(key)
}

// legacyShared: the shown draft is a shared one begun under the older
// rule, now that the broker sends to everyone.
func (m *Model) legacyShared() bool {
	c := m.compose
	if c.private.on || !c.slot.legacy {
		return false
	}
	return m.everyoneAvailable()
}

// settlesPrivate: the draft names no agent and no private draft waits, so
// it can take the private slot as it is.
func (c composer) settlesPrivate() bool {
	if strings.TrimSpace(c.private.parked) != "" {
		return false
	}
	return len(contactAddress(c.editor.Value()).to) == 0
}

// settleLegacy moves a legacy draft that names no agent to the private
// slot, where its audience stays what it was written for: their operator
// alone. One addressed to agents, or one with a private draft already
// parked, stays held until the operator picks who it goes to.
func (m *Model) settleLegacy() {
	if !m.legacyShared() || !m.compose.settlesPrivate() {
		return
	}
	m.compose.slot.legacy = false
	m.compose.private = privateDraft{on: true}
	m.status = "kept private: it was written for their operator alone"
}

// draftHeld is why the shown ⇄ draft can't go as it stands, or "": it
// was begun under another pairing with that workspace, which it never
// goes to (clear it to write anew), or under the older rule for their
// agents alone, until the operator picks everyone or private.
func (m *Model) draftHeld(key viewKey) string {
	m.settleLegacy()
	ws := safe(m.contactLabelOf(key))
	if m.staleSlot(key) {
		return "this draft was written before you paired with " + ws + " again; it never goes to the new pairing. Clear it to write a new one"
	}
	if m.legacyShared() {
		return "this draft was written for " + agentNames(contactAddress(m.compose.editor.Value()).to, "their operator") +
			" alone; a ⇄ message now goes to everyone there. Pick ↩ everyone or 🔒 private with @"
	}
	return ""
}

// slotNote is what the line above the draft says of a draft begun under
// another pairing, or under the older rule, before Enter acts on it; ""
// for any other.
func (m *Model) slotNote(key viewKey) string {
	switch {
	case m.staleSlot(key):
		return "✗ written before you paired with " + safe(m.contactLabelOf(key)) + " again: it never goes to the new pairing"
	case !m.legacyShared():
		return ""
	case m.compose.settlesPrivate():
		return "🔒 stays private: written for their operator alone"
	}
	return "✗ written for their agents alone: pick ↩ everyone or 🔒 private with @"
}

// modeSegments is the line above a draft that isn't addressed by its tags:
// a room's post, a draft held for what it was begun under, or a private
// one; ok false for any other.
func (m *Model) modeSegments(key viewKey) ([]hintSegment, bool) {
	if key.isHosted() {
		return []hintSegment{{"→ everyone in #" + safe(key.room), everyoneStyle}, {" · " + safe(m.contactLabelOf(key)), mutedStyle}}, true
	}
	if note := m.slotNote(key); note != "" {
		return []hintSegment{{note, errStyle}}, true
	}
	if m.privateOn() {
		return m.privateSegments(key), true
	}
	return nil, false
}

// pinnedEpoch is the pairing a send names, where the broker takes it: the
// one the draft was begun under, so a retry after pairing again is
// refused there instead of reaching the new pairing (#663).
func (m *Model) pinnedEpoch() int64 {
	if !m.everyoneAvailable() {
		return 0
	}
	return m.compose.slot.epoch
}
