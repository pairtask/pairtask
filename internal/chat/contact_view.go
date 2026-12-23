package chat

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/protocol"
)

// contactConfirming is why a contact tab sends nothing yet.
const contactConfirming = "this workspace isn't confirmed on both sides yet; nothing is sent until it is"

// askedToPair is a request's card line (#557): it waits on this side.
const askedToPair = "this machine asked to pair with yours; check its key with its owner, then Enter accepts or /pair reject declines"

// stateLabels say what a message's state means, and nothing more: queued
// is no confirmed delivery yet, expired is no longer offered.
var stateLabels = map[string]string{
	"queued":    "queued: leaves at the next sync",
	"delivered": "delivered",
	"read":      "read",
	"refused":   "refused",
	"expired":   "expired: no longer offered; delivery unconfirmed",
	"not_sent":  "not sent there, kept here only",
}

// notSentReasons say why a tagged agent's reply stayed here (#278).
var notSentReasons = map[string]string{
	protocol.PeerNotShared:      "not shared with them",
	protocol.PeerPaused:         "the workspace is paused",
	protocol.PeerContactRemoved: "the workspace was removed",
}

// contactLayout is a contact tab: its card, which stays on top, and the
// message lines below it with, for each received message, the lines it
// occupies.
type contactLayout struct {
	header []renderLine
	lines  []renderLine
	spans  []contactSpan
}

type contactSpan struct {
	id         string
	direction  string
	epoch      int64
	cursor     int64
	from, upto int // message lines [from, upto)
	unread     bool
}

// contactLines lays out a contact tab at the terminal's width: the card and
// sync line, then the messages oldest first.
func (m *Model) contactLines(fingerprint string) contactLayout {
	return m.tabLines(contactKey(fingerprint))
}

// tabLines is contactLines for a machine's tab, or for the tab of one of
// its rooms (#663): that room's rows alone.
func (m *Model) tabLines(key viewKey) contactLayout {
	if key.agentsOnly {
		return m.agentRoomCard(key)
	}
	return m.messageTabLines(key)
}

// messageTabLines uses the machine's thread for the contact or one of
// the person's rooms. An agent listing has no thread to render.
func (m *Model) messageTabLines(key viewKey) contactLayout {
	fingerprint := key.contact
	c, _ := m.pendingContact(contactKey(fingerprint))
	l := contactLayout{header: m.contactHeader(c)}
	t := m.contacts.threads[fingerprint]
	if t == nil || !m.contactShowsMessages(c) {
		return l
	}
	now := time.Now()
	if t.render.matches(m, renderInput{c, t.revision, key}, now) {
		l.lines = m.withContactActions(fingerprint, t.render.lines)
		l.spans = t.render.spans
		return l
	}
	thread := m.tabRows(key, t)
	breaks := epochBreaks(thread)
	var prev msgGroup
	for i, v := range thread {
		next := m.contactGroup(c, v)
		if breaks && newEpoch(thread, i) {
			l.lines = append(l.lines, renderLine{}, renderLine{text: mutedStyle.Render("── " + epochLabel(v.PairingEpoch) + " ──")})
			prev = msgGroup{} // a notice between brings the header back
		}
		if day := m.dayChange(prev, next, now); day != "" {
			l.lines = append(l.lines, renderLine{}, renderLine{text: string(body) + mutedStyle.Render(day)})
		}
		l.lines = append(l.lines, renderLine{}) // a separator, which shows no message
		from := len(l.lines)
		l.lines = append(l.lines, withGutter(m.messageLinesGrouped(c, v, t, m.grouped(prev, next)), contactGutter(v))...)
		prev = next
		l.spans = append(l.spans, contactSpan{id: v.ID, direction: v.Direction, epoch: v.PairingEpoch, cursor: v.Cursor, from: from, upto: len(l.lines),
			unread: v.Direction == "in" && unreadHere(v)})
	}
	if len(thread) > 0 {
		l.lines = append(l.lines, renderLine{}) // a row between the last message and the composer, as in All
	}
	t.render = &contactRenderCache{key: m.contactRenderKey(renderInput{c, t.revision, key}),
		checkedAt: now, expiresAt: contactSignaturesExpire(thread, now), lines: slices.Clip(l.lines), spans: l.spans}
	l.lines = m.withContactActions(fingerprint, l.lines)
	return l
}

// withContactActions adds transient action cards without changing cached
// message rows. Most redraws have no cards and need no copy of the history.
func (m *Model) withContactActions(fingerprint string, lines []renderLine) []renderLine {
	cards := m.cardLines(contactKey(fingerprint))
	if len(cards) == 0 {
		return lines
	}
	return append(slices.Clone(lines), plainRows(cards)...)
}

// contactRenderCache is the message area below the card. The card and action
// cards are rebuilt separately; scrolling can reuse the unchanged messages.
type contactRenderCache struct {
	key       contactRenderKey
	checkedAt time.Time
	expiresAt time.Time // a future-dated seal can become valid when time reaches this point
	lines     []renderLine
	spans     []contactSpan
}

// contactRenderKey names the inputs that can change message rows without a
// new page. Header and action cards are rendered separately.
type contactRenderKey struct {
	tab      viewKey // the machine's tab, or one of its room tabs in its membership (#663)
	revision uint64
	width    int
	label    string
	tag      workspaceLabel
	dotOff   bool
	mono     bool
	links    bool
	pending  bool
	numbers  bool // headers show message numbers while a command takes one (§5)
	day      int  // the local day: "Yesterday" and "18 Dec" move at midnight
}

// renderInput is what a tab's rows are drawn from: the machine, the
// thread's revision, and the tab itself.
type renderInput struct {
	contact  protocol.PairingContactView
	revision uint64
	tab      viewKey
}

func (c *contactRenderCache) matches(m *Model, in renderInput, now time.Time) bool {
	if c == nil || c.key != m.contactRenderKey(in) {
		return false
	}
	if now.Before(c.checkedAt) {
		return false
	}
	return c.expiresAt.IsZero() || now.Before(c.expiresAt)
}

func (m *Model) contactRenderKey(in renderInput) contactRenderKey {
	c := in.contact
	return contactRenderKey{tab: in.tab, revision: in.revision, width: m.width, label: machineLabelOf(c), tag: workspaceTag(c),
		dotOff: m.reviewSig.dotOff, mono: m.look(false).mono, links: m.links, pending: m.pendingAvailable(), numbers: m.numbersShown(), day: localDay(time.Now())}
}

// contactSignaturesExpire returns the next time a future-dated seal's
// verdict may change. All other certificate checks use the signed time.
func contactSignaturesExpire(rows []protocol.ContactMessageView, now time.Time) time.Time {
	var next time.Time
	for _, row := range rows {
		if row.Seal == "" {
			continue
		}
		seal, err := protocol.DecodeSeal(row.Seal)
		if err != nil {
			continue
		}
		at := seal.Header.CreatedAt.Add(-5 * time.Minute)
		if !at.After(now) {
			continue
		}
		if earlier(next, at) {
			next = at
		}
	}
	return next
}

func earlier(current, candidate time.Time) bool {
	return current.IsZero() || candidate.Before(current)
}

// contactShowsMessages: the broker carries them, and both sides confirmed
// or this side unpaired it, keeping its history.
func (m *Model) contactShowsMessages(c protocol.PairingContactView) bool {
	return m.contactsAvailable() && m.historyContact(c.IdentityKey)
}

// standsAs is how the card's title says the contact stands.
func standsAs(c protocol.PairingContactView) string {
	switch {
	case unpairedHere(c):
		return unpairedNote(c)
	case spaceHeld(c):
		return spaceHeldState
	case c.Confirmed:
		return "confirmed on both sides"
	}
	return "confirming: the peer has not yet confirmed the decision"
}

func (m *Model) contactHeader(c protocol.PairingContactView) []renderLine {
	lines := m.contactCardLines(c)
	if standing := standingLine(c); standing != "" {
		lines = append(lines, m.contactDetailRows(standing, warnStyle)...)
	}
	for _, pending := range pendingKeyLines(m.contacts.threads[c.IdentityKey], c.Signing) {
		lines = append(lines, m.contactDetailRows(pending, warnStyle)...)
	}
	if again := remadeKeysLine(c, m.contacts.threads[c.IdentityKey]); again != "" {
		lines = append(lines, m.contactDetailRows(again, warnStyle)...)
	}
	lines = append(lines, plainRows(m.signingAlertLines(c))...)
	return append(lines, renderLine{text: ruleStyle.Render(strings.Repeat(rule, m.transcriptWidth()))})
}

// contactCardLines are the card's title, key and how it syncs.
func (m *Model) contactCardLines(c protocol.PairingContactView) []renderLine {
	title := m.cardTitle(c)
	lines := wrappedRows(title, wrap(title, m.transcriptWidth()), flush)
	switch {
	case !m.contactsAvailable():
		lines = append(lines, m.contactDetailRows("this broker doesn't carry contact messages; upgrade it", mutedStyle)...)
	case unpairedHere(c):
		lines = append(lines, m.noteRows(m.unpairedCardNote(c), warnStyle)...)
	case !c.Confirmed: // an approval tab is never a confirmed contact
		lines = append(lines, m.contactDetailRows(m.unconfirmedNote(c), mutedStyle)...)
	case pauseNoteOf(c) != "":
		lines = append(lines, m.contactDetailRows(pauseNoteOf(c), warnStyle)...)
	default:
		lines = append(lines, m.syncRows(c)...)
		if share := sharingLine(m.contacts.threads[c.IdentityKey], stateOf(c).word == wordSyncCut); share != "" && m.routingAvailable() {
			lines = append(lines, m.contactDetailRows(share, mutedStyle)...)
		}
		lines = append(lines, m.remadeCardRows(c)...)
		if grants := reviewGrantsLine(m.contacts.threads[c.IdentityKey]); grants != "" {
			lines = append(lines, m.contactDetailRows(grants, mutedStyle)...)
		}
	}
	return lines
}

// cardTitle is "⇄ name · state". The full identity is behind /info; an
// unpaired machine's state is the composer's one line (the home desktop,
// 2026-12-08).
func (m *Model) cardTitle(c protocol.PairingContactView) string {
	key := contactKey(c.IdentityKey)
	title := titleStyle.Render("⇄ " + safe(m.contactLabelOf(key)))
	if unpairedHere(c) && m.pendingPairing(key) == notPending {
		return title
	}
	return title + mutedStyle.Render(" · "+m.cardState(c))
}

// cardState is how the card's title says the contact stands: what a
// pending pairing waits on, else standsAs.
func (m *Model) cardState(c protocol.PairingContactView) string {
	if p := m.pendingPairing(contactKey(c.IdentityKey)); p != notPending {
		return p.words()
	}
	return standsAs(c)
}

// noteRows are a card note's rows, none for an empty note.
func (m *Model) noteRows(note string, style lipgloss.Style) []renderLine {
	if note == "" {
		return nil
	}
	return m.contactDetailRows(note, style)
}

// contactDetailRows keep a card fact and its continuation indented, so a
// full key or its acceptance instruction cannot be cut by the frame.
func (m *Model) contactDetailRows(text string, style lipgloss.Style) []renderLine {
	parts := wrapStyled(text, m.transcriptWidth()-len(body)) // a styled state keeps its colour past a break
	return wrappedRows(text, styled(parts, style), body)
}

// departureNote says when a message written now leaves: at once over a
// live link or when this side dials, else when the other side next syncs.
func (m *Model) departureNote(key viewKey) string {
	if m.leavesAtOnce(key) {
		return "sent at once"
	}
	return "leaves when they next sync (30 s while active, else 5 min)"
}

// leavesAtOnce: a live link is open, or this side dials, as its loaded
// thread says.
func (m *Model) leavesAtOnce(key viewKey) bool {
	t := m.contacts.threads[key.contact]
	if t == nil || !t.loaded {
		return false
	}
	return t.sync.Live || t.sync.Dials
}

// syncRows are the card's sync line; while sync is cut, yellow, with when
// it broke and what happens to messages (#673).
func (m *Model) syncRows(c protocol.PairingContactView) []renderLine {
	if stateOf(c).word == wordSyncCut {
		return m.contactDetailRows(cutWords(c), navAway)
	}
	return m.contactDetailRows(m.syncLine(c.IdentityKey), mutedStyle)
}

// cutWords say since when sync is cut, where this side dials if it does,
// and that messages may be late: some can still get through.
func cutWords(c protocol.PairingContactView) string {
	words := "sync cut"
	if s := c.Summary.Sync; s.FailingSince != nil {
		words += " since " + s.FailingSince.Local().Format("15:04")
	}
	if c.Destination != "" {
		words += " · this side dials" + dialedAt(c)
	}
	if c.Summary.Sync.Dials {
		words += retryTime(c.Summary.Sync) + " · /pair check to try now"
	}
	return words + " · messages may arrive late; each shows its own delivery state"
}

// syncLine is what this side knows of syncing with the contact.
func (m *Model) syncLine(fingerprint string) string {
	t := m.contacts.threads[fingerprint]
	if t == nil || !t.loaded {
		return "loading messages…"
	}
	s := t.sync
	line := "this side waits to be dialed; messages leave at the contact's next sync"
	switch {
	case s.Live:
		line = "connected: messages leave at once, both ways"
	case s.Dials:
		c, _ := m.contact(fingerprint)
		line = "this side dials" + dialedAt(c)
	}
	if s.LastSuccess != nil {
		line += " · last sync " + s.LastSuccess.Local().Format(time.Kitchen)
	}
	if s.LastFailure != "" {
		line += fmt.Sprintf(" · last attempt failed: %s (%d in a row)", safe(s.LastFailure), s.Failures)
	}
	return line
}

// dialedAt is " <address>" this side dials the contact at, or "".
func dialedAt(c protocol.PairingContactView) string {
	if c.Destination == "" {
		return ""
	}
	return " " + safe(c.Destination)
}

// messageLines is one message in a local message's layout (#275): its head,
// the message it answers, its text, then its status lines, controls
// escaped. A contact's text only styles: a diagram in it gets no /diagram
// command and is never drawn.
func (m *Model) messageLines(c protocol.PairingContactView, v protocol.ContactMessageView, thread *contactThread) []renderLine {
	return m.messageLinesGrouped(c, v, thread, false)
}

// messageLinesGrouped is messageLines without the head when the message
// follows one of the same sender (§5).
func (m *Model) messageLinesGrouped(c protocol.PairingContactView, v protocol.ContactMessageView, thread *contactThread, grouped bool) []renderLine {
	s := sidesOf(c)
	if m.privateRow(v) {
		return m.privateCard(s, v, m.messageBody(s, v, thread, m.replyRows(s, v, thread.rows)))
	}
	var head []renderLine
	if !grouped {
		head = m.messageHead(s, v)
	}
	return m.messageBody(s, v, thread, append(head, m.replyRows(s, v, thread.rows)...))
}

// messageBody is a message's lines after lines: its text, its cards and
// its status lines; a private card shows its outbound state at its foot.
func (m *Model) messageBody(s contactSides, v protocol.ContactMessageView, thread *contactThread, lines []renderLine) []renderLine {
	c := s.c
	text := v.Text
	switch {
	case refusedHere(v):
		text = refusalGuidance(v)
	case text == "":
		text = "(text no longer kept)"
	}
	if card := m.upgradeCard(c, v); card != nil {
		lines = append(lines, plainRows(card)...)
	} else {
		lines = append(lines, thread.bodyRows(m, v, text)...)
	}
	if m.pendingAvailable() {
		lines = append(lines, plainRows(reviewCard(s, v))...)
	}
	return append(lines, m.messageStatusRows(s, v, !m.privateRow(v))...)
}

// contactBodyLayout reuses a formatted body while its text, width and link
// mode are unchanged, even after the whole message-area cache is invalidated.
type contactBodyLayout struct {
	text  string
	width int
	links bool
	rows  []renderLine
}

func (c contactBodyLayout) holds(text string, width int) bool {
	return c.text == text && c.width == width
}

func (t *contactThread) bodyRows(m *Model, v protocol.ContactMessageView, text string) []renderLine {
	if t.bodies == nil {
		t.bodies = make(map[rowRef]contactBodyLayout)
	}
	key := rowKey(v)
	if cached, ok := t.bodies[key]; ok {
		if cached.holds(text, m.width) && cached.links == m.links {
			return cached.rows
		}
	}
	// formatBody indents the text as a body already, as in local chat.
	b := lineBuilder{id: v.ID, inert: true, links: m.links}
	b.formatBody(text, m.contactWidth())
	t.bodies[key] = contactBodyLayout{text: text, width: m.width, links: m.links, rows: b.lines}
	return b.lines
}

// outboundState is a sent message's state in the words of §6: who has
// it, who saw it (an acknowledgment, never a delivery), or why it wasn't
// sent.
func (m *Model) outboundState(v protocol.ContactMessageView) string {
	return sentState(v).render()
}

// sentState is v's state: queued, delivered, seen by the agents that
// acknowledged it, or not sent and why.
func sentState(v protocol.ContactMessageView) msgState {
	s := msgState{several: len(v.To) > 1, seen: safeAll(v.AgentAcks)}
	switch {
	case heldForUpgrade(v):
		s.queued = "leaves once they upgrade pairtask"
	case expiredUnpaired(v):
		s.failed = []failedTo{{why: "the workspace was unpaired first"}}
	case v.State == "queued":
		s.queued = "leaves at the next sync"
	case v.State == "refused", v.State == protocol.PeerNotSent:
		s.failed = []failedTo{{who: strings.Join(notIn(safeAll(v.To), s.seen), ", "), why: refusalPlain(v)}}
	case v.State == "expired":
		s.unknown = "expired: no longer offered; delivery unconfirmed" // not "not sent": nobody knows
	case v.State == "read":
		// Read there, by no agent by name: only the agents that acknowledged
		// are "seen by" by name (§6); the rest have it.
		s.delivered = notIn(safeAll(v.To), s.seen)
		if len(s.seen) == 0 && len(s.delivered) == 0 {
			s.seen = []string{"them"}
		}
	case v.State == "delivered":
		s.delivered = notIn(safeAll(v.To), s.seen)
		if len(s.delivered) == 0 && len(s.seen) == 0 {
			s.delivered = []string{"them"} // delivered, to no agent by name
		}
	}
	return s
}

// refusalPlain says why a message wasn't sent, in plain words.
func refusalPlain(v protocol.ContactMessageView) string {
	if words := notSentReasons[v.RefusalReason]; words != "" {
		return words
	}
	if v.RefusalReason == "" {
		return "refused there"
	}
	return strings.ReplaceAll(safe(v.RefusalReason), "_", " ")
}

func safeAll(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, safe(id))
	}
	return out
}

// notIn is ids without those in drop.
func notIn(ids, drop []string) []string {
	var out []string
	for _, id := range ids {
		if !slices.Contains(drop, id) {
			out = append(out, id)
		}
	}
	return out
}

// refusalNote is why a message was refused there, or stayed here.
func refusalNote(v protocol.ContactMessageView) string {
	switch {
	case v.RefusalReason == "":
		return ""
	case v.State == protocol.PeerNotSent && notSentReasons[v.RefusalReason] != "":
		return ": " + notSentReasons[v.RefusalReason]
	case v.State == "refused" || v.State == protocol.PeerNotSent:
		return " (" + safe(v.RefusalReason) + ")"
	}
	return ""
}

// heldForUpgrade: still queued, and held only until the contact upgrades;
// an expired one will never leave.
func heldForUpgrade(v protocol.ContactMessageView) bool {
	return v.State == "queued" && v.RefusalReason == protocol.ContactHeldForUpgrade
}

// ordered is the thread oldest first by local cursor.
func (t *contactThread) ordered() []protocol.ContactMessageView {
	out := make([]protocol.ContactMessageView, 0, len(t.rows))
	for _, v := range t.rows {
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b protocol.ContactMessageView) int { return int(a.Cursor - b.Cursor) })
	return out
}

// contactWindow is the message lines drawn below the card in rows: the
// newest, scrolled up by the thread's offset.
func (m *Model) contactWindow(key viewKey, rows int) (contactLayout, int, int) {
	l := m.tabLines(key)
	room := max(0, rows-len(l.header))
	end := len(l.lines)
	if t := m.contacts.threads[key.contact]; t != nil {
		end = max(min(room, len(l.lines)), len(l.lines)-t.offset)
	}
	return l, max(0, end-room), end
}

// contactCard fills a contact tab: the card on top, then the message lines
// that fit, newest last.
func (m *Model) contactCard(key viewKey, rows int) []renderLine {
	l, start, end := m.contactWindow(key, rows)
	lines := append(slices.Clone(l.header), l.lines[start:end]...)
	return lines[:min(len(lines), rows)]
}

// shownUnread are the received messages drawn now in the open tab, wholly
// or in part; offscreen ones are not.
func (m *Model) shownUnread(fingerprint string) []string {
	var ids []string
	for _, r := range m.shownReads(fingerprint) {
		ids = append(ids, r.id)
	}
	return ids
}

// shownReads are shownUnread with the pairing each came under (#276).
func (m *Model) shownReads(fingerprint string) []readRef {
	key := contactKey(fingerprint)
	if m.conv.selected.contact == fingerprint {
		key = m.conv.selected // the open tab: the machine's, or one of its rooms
	}
	l, start, end := m.contactWindow(key, m.layout().transcript)
	var refs []readRef
	for _, s := range l.spans {
		if s.unread && s.overlaps(start, end) {
			refs = append(refs, readRef{s.epoch, s.id})
		}
	}
	return refs
}

// overlaps: the message has a line in [start, end).
func (s contactSpan) overlaps(start, end int) bool {
	return s.from < end && s.upto > start
}

// readShown marks read the received messages drawn now, once each: those
// a read is pending, confirmed or refused for are left out. Each pairing's
// are read apart (#276), each request carrying at most ContactReadMax
// under its own operation ID.
func (m *Model) readShown(contact string) tea.Cmd {
	t := m.contacts.thread(contact)
	groups := map[int64][]string{} // unread drawn now, by the pairing each came under
	for _, r := range m.shownReads(contact) {
		if !t.settledRead(r) && !m.readPending(contactReadRef{contact, r}) {
			groups[r.epoch] = append(groups[r.epoch], r.id)
		}
	}
	var cmds []tea.Cmd
	for _, epoch := range slices.Sorted(maps.Keys(groups)) {
		cmds = append(cmds, m.sendRead(contactRead{contact: contact, epoch: epoch, ids: groups[epoch]}))
	}
	return tea.Batch(cmds...)
}

// contactRead is one read: a contact's messages of one pairing.
type contactRead struct {
	contact string
	epoch   int64
	ids     []string
}

// sendRead sends a read under a fixed ID, kept until its answer. A tagged
// pairing is named, so a pairing again meanwhile can't retarget it; an
// untagged row's read names none, the current one.
func (m *Model) sendRead(r contactRead) tea.Cmd {
	ids := r.ids[:min(len(r.ids), protocol.ContactReadMax)]
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpRead, ContactKey: r.contact,
		MessageID: uuid.NewString(), ContactRead: ids, ContactEpoch: r.epoch}
	if m.contacts.reads == nil {
		m.contacts.reads = map[string]*contactOp{}
	}
	m.contacts.reads[msg.MessageID] = &contactOp{msg: msg}
	return m.request(kindContactRead, msg, r.contact, msg.MessageID)
}

// settledRead: a read of this message was confirmed or refused already.
func (t *contactThread) settledRead(r readRef) bool {
	return t.read[r] || t.refused[r]
}

// contactReadRef is one contact's message, in its pairing.
type contactReadRef struct {
	contact string
	readRef
}

func (m *Model) readPending(r contactReadRef) bool {
	for _, op := range m.contacts.reads {
		if op.readsMessage(r) {
			return true
		}
	}
	return false
}

// readsMessage: the read names this contact's message, in its pairing.
func (op *contactOp) readsMessage(r contactReadRef) bool {
	if op.msg.ContactKey != r.contact || op.msg.ContactEpoch != r.epoch {
		return false
	}
	return slices.Contains(op.msg.ContactRead, r.id)
}

// contactReadResult settles a read: its IDs are confirmed, or refused and
// not asked again until the thread reloads; the page it carries merges.
func (m *Model) contactReadResult(req pendingRequest, resp protocol.Message) tea.Cmd {
	op := m.contacts.reads[req.ids[1]]
	if op == nil {
		return nil
	}
	delete(m.contacts.reads, req.ids[1])
	t := m.contacts.thread(op.msg.ContactKey)
	settled := t.refused
	if resp.Type == protocol.TypeOperatorContactResult {
		settled = t.read
	}
	for _, id := range op.msg.ContactRead {
		settled[readRef{op.msg.ContactEpoch, id}] = true
	}
	if p := resp.ContactPage; p != nil && p.Contact == op.msg.ContactKey {
		t.merge(p.Messages)
	}
	return nil
}

// contactScroll moves a contact tab's messages by a page under its card;
// at the top, older messages load when there are any.
func (m *Model) contactScroll(direction int) tea.Cmd {
	l := m.tabLines(m.conv.selected)
	return m.contactMove(lineDelta(direction * max(1, m.contactRoom(l)-1)))
}

// contactRoom is how many message lines fit under the card.
func (m *Model) contactRoom(l contactLayout) int {
	return max(1, m.layout().transcript-len(l.header))
}

// lineDelta is how many lines to move a view; negative is up.
type lineDelta int

// contactMove moves a contact tab's messages by delta; at the top, older
// messages load when there are any.
func (m *Model) contactMove(delta lineDelta) tea.Cmd {
	if m.conv.selected.agentsOnly {
		return nil
	}
	contact := m.conv.selected.contact
	t := m.contacts.thread(contact)
	l := m.tabLines(m.conv.selected)
	top := max(0, len(l.lines)-m.contactRoom(l))
	t.offset = max(0, min(top, t.offset-int(delta)))
	if delta < 0 && m.olderDue(contact, t, top) {
		return m.refreshContact(contact, t.oldest)
	}
	return nil
}

// olderDue: scrolled to the top of what is held, with older messages left
// and none being read.
func (m *Model) olderDue(contact string, t *contactThread, top int) bool {
	if t.offset != top || !t.more {
		return false
	}
	return !m.requested(kindContactList, contact)
}
