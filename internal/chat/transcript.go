package chat

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pairtask/pairtask/internal/protocol"
)

// renderLine is one visual line of the transcript: the entry it belongs to,
// the logical line within the entry (src) and the cell offset of this wrapped
// segment within that logical line (col). Anchoring by src and col keeps the
// same text in view when a resize re-wraps it. Selection uses the soft
// break's missing spaces and ignores the display indent.
type renderLine struct {
	id        string
	src, col  int
	text      string
	clipboard copyLayout
}

// indent is the prefix of an entry's wrapped lines.
type indent string

const (
	flush  indent = ""
	body   indent = "  "
	under  indent = "    " // a message's line under its header: the body's indent and bodyInset
	bullet indent = "  · "
)

// transcriptWidth is the width entries are laid out at.
func (m *Model) transcriptWidth() int {
	return max(minWidth, m.width)
}

// transcript lays out every visible entry at the current width.
func (m *Model) transcript() []renderLine {
	var lines []renderLine
	var prev msgGroup
	now := time.Now()
	for _, e := range m.timeline.order {
		if e.msg.Seq <= m.cutoff || !m.inView(e, m.conv.selected) {
			continue
		}
		next := m.entryGroup(e)
		if day := m.dayChange(prev, next, now); day != "" {
			// The day row belongs to the entry below it, before its own
			// lines, so scrolling can anchor on it.
			id := e.msg.MessageID
			lines = append(lines, renderLine{id: id, src: -2}, renderLine{id: id, src: -1, text: string(body) + mutedStyle.Render(day)})
		}
		lines = append(lines, m.entryLines(e, m.grouped(prev, next))...)
		prev = next
	}
	lines = append(lines, m.transcriptCards()...)
	if len(lines) > 0 && m.layout().transcript >= roomyTranscript {
		lines = append(lines, renderLine{}) // a row between the last message and the composer (#673)
	}
	return lines
}

// transcriptCards are the cards below the messages: what the operator just
// did (#305), then what waits elsewhere.
func (m *Model) transcriptCards() []renderLine {
	lines := plainRows(m.cardLines(m.conv.selected))
	if card := m.waitingCard(m.conv.selected); card != nil {
		lines = append(append(lines, renderLine{}), plainRows(card)...)
	}
	return lines
}

// roomyTranscript is the least transcript height that spares a blank row
// above the composer.
const roomyTranscript = 12

// readingWidth is the width messages wrap at: the pane's, at most 100
// columns, so a wide pane keeps lines short enough to read (#673).
func (m *Model) readingWidth() int { return min(m.transcriptWidth(), 100) }

// entryLines lays out one entry as logical lines, each wrapped to the
// width; grouped, it follows a message of the same sender and drops its
// header (§5).
func (m *Model) entryLines(e *entry, grouped bool) []renderLine {
	width := m.readingWidth()
	b := lineBuilder{id: e.msg.MessageID, seq: e.msg.Seq, renders: e.drawingsFor()}
	b.add([]string{""}, flush)
	if grouped {
		b.src++ // the header's logical line stays numbered, so anchors hold when grouping changes
	} else {
		b.addRows(e.headerAt(headerKey{width - gutterWidth, m.conv.selected, m.numbersShown(), m.namesVersion()}, m.entryHeader))
	}
	width -= bodyInset // what is under the header
	if e.msg.InReplyTo != "" {
		b.add([]string{m.replyLine(e, width-gutterWidth)}, under)
	}
	if e.omitted {
		b.add([]string{mutedStyle.Render("[text not available: this message exceeds the history page size]")}, under)
	} else {
		b.addLaidOut(e.bodyAt(width, m.links))
	}
	b.addRows(inset(m.claimLines(e, width)))
	if status := m.statusText(e); status != "" {
		b.addRows(e.statusAt(status, width))
	}
	if e.gapBelow {
		b.add([]string{warnStyle.Render("── older messages may be missing here · /history loads them ──")}, under)
	}
	return withGutter(b.lines, m.gutterMark(e))
}

// bodyInset is how far a message's lines start right of its header (the
// chat design of 2026-12-23, §2): only a sender's name starts at the
// header's column, so a bold heading inside a message can't pass for one.
const bodyInset = 2

// inset moves lines bodyInset cells right, in a slice of its own: the
// lines may be a cache's.
func inset(lines []renderLine) []renderLine {
	out := make([]renderLine, len(lines))
	for i, l := range lines {
		if l.text != "" {
			l.text = strings.Repeat(" ", bodyInset) + l.text
			l.clipboard.indent += bodyInset
		}
		out[i] = l
	}
	return out
}

// The room view's gutter (#673): two columns before every line of a
// message; a yellow bar on each line of one that waits for your ack.
const gutterWidth = 2

// gutterMark is the gutter of e's lines.
func (m *Model) gutterMark(e *entry) string {
	if e.direction == "received" && m.ackState(e) == AckNeeded {
		return neededGutter
	}
	return string(body)
}

// neededGutter is the bar, rendered once: the transcript asks for it on
// every line of every waiting message at each frame.
var neededGutter = needStyle.Render("▌") + " "

// withGutter puts the gutter before each line: a body line's indent takes
// it, a flush line moves over, and copying never takes it.
// A blank gutter is the body indent itself, so body lines stay as they are
// and only flush lines move: no string is built for them each frame.
func withGutter(lines []renderLine, mark string) []renderLine {
	for i := range lines {
		l := &lines[i]
		switch {
		case l.text == "":
		case strings.HasPrefix(l.text, string(body)):
			if mark != string(body) {
				l.text = mark + l.text[len(body):]
			}
		default:
			l.text = mark + l.text
			l.clipboard.indent += gutterWidth
		}
	}
	return lines
}

// lineBuilder numbers logical lines and the offsets of their wrapped parts.
type lineBuilder struct {
	id      string
	seq     uint64          // the message number diagram labels refer to; 0 for none
	renders *diagramRenders // nil draws without a cache
	inert   bool            // diagrams stay plain code: no label, no drawing
	links   bool
	src     int
	lines   []renderLine
}

// bodyLayout is an entry's body laid out at one width, with logical line
// numbers starting at 0. Formatting the body is the costly part of a redraw
// and depends on the body (its hash), width, link mode and entry number.
type bodyLayout struct {
	hash  string
	width int
	links bool
	lines []renderLine
	srcs  int // logical lines used
}

// bodyAt reuses the body until its hash, width or hyperlink mode changes.
func (e *entry) bodyAt(width int, links bool) *bodyLayout {
	if e.body.fits(e.hash, width) && e.body.links == links {
		return e.body
	}
	b := lineBuilder{id: e.msg.MessageID, seq: e.msg.Seq, renders: e.drawingsFor(), links: links}
	b.formatBody(payloadText(e.msg.Payload), width)
	e.body = &bodyLayout{hash: e.hash, width: width, links: links, lines: inset(b.lines), srcs: b.src}
	return e.body
}

// headerKey is what an entry's header depends on besides the message's
// own fields, which don't change: the width, the open conversation, which
// decides the recipient (§5), and whether numbers show.
type headerKey struct {
	width   int
	sel     viewKey
	numbers bool
	names   int // the name colours' version; -1 while names are ink
}

// headerLayout is an entry's header for one key.
type headerLayout struct {
	key   headerKey
	parts []renderLine
}

func (e *entry) headerAt(key headerKey, render func(*entry) []renderLine) []renderLine {
	if h := e.header; h != nil && h.key == key {
		return h.parts
	}
	e.header = &headerLayout{key: key, parts: render(e)}
	return e.header.parts
}

// statusLayout is an entry's delivery-state lines for one state text and
// width; the text is cheap to build, wrapping and styling it is not.
type statusLayout struct {
	text  string
	width int
	parts []renderLine
}

// fits reports whether this layout is of the given state text and width.
func (s *statusLayout) fits(text string, width int) bool {
	return s != nil && s.text == text && s.width == width
}

func (e *entry) statusAt(text string, width int) []renderLine {
	if e.status.fits(text, width) {
		return e.status.parts
	}
	e.status = &statusLayout{text: text, width: width, parts: inset(statusLines(e, text, width))}
	return e.status.parts
}

// fits reports whether this layout is of the given body at the given width.
func (l *bodyLayout) fits(hash string, width int) bool {
	return l != nil && l.hash == hash && l.width == width
}

// addLaidOut appends a laid-out body after the lines already built.
func (b *lineBuilder) addLaidOut(l *bodyLayout) {
	for _, line := range l.lines {
		line.src += b.src
		b.lines = append(b.lines, line)
	}
	b.src += l.srcs
}

func (b *lineBuilder) add(parts []string, in indent) {
	col := 0
	for _, part := range parts {
		b.lines = append(b.lines, renderLine{id: b.id, src: b.src, col: col, text: string(in) + part, clipboard: copyLayout{indent: len(in)}})
		col += ansi.StringWidth(ansi.Strip(part))
	}
	b.src++
}

func (b *lineBuilder) addRows(rows []renderLine) {
	base, end := 0, 0
	for i, row := range rows {
		if i > 0 && !row.clipboard.wrapped {
			base = end
		}
		row.id, row.src = b.id, b.src
		row.col += base
		end = row.col + ansi.StringWidth(row.text)
		b.lines = append(b.lines, row)
	}
	b.src++
}

// statusText is the entry's delivery state on one line: a received message
// leads with its acknowledgment mark, a sent one with a bullet.
func (m *Model) statusText(e *entry) string {
	if e.direction == "received" {
		return m.receivedStatus(e)
	}
	return m.sentStatus(e)
}

// statusLines wraps the delivery state; a sent message's is muted. The last
// column stays empty, so a full row doesn't look cut off.
func statusLines(e *entry, text string, width int) []renderLine {
	parts := wrapStyled(text, width-len(body)-1) // the text comes styled
	for i, part := range parts {
		parts[i] = plainBreaks.Replace(part)
	}
	return wrappedRows(plainBreaks.Replace(text), parts, body)
}

func styled(parts []string, style lipgloss.Style) []string {
	for i, p := range parts {
		parts[i] = style.Render(p)
	}
	return parts
}

// entryHeader is the message's one header row (§5): who, their machine
// when it isn't this one, the recipient when it isn't everyone here, the
// time; the number only while a command that takes one is being typed.
func (m *Model) entryHeader(e *entry) []renderLine {
	width := m.readingWidth() - gutterWidth
	return []renderLine{{text: m.entryHead(e).render(width, m.numbersShown())}}
}

// entryHead is what e's header says.
func (m *Model) entryHead(e *entry) msgHead {
	h := msgHead{seq: e.msg.Seq}
	if e.msg.TS != nil {
		h.at = *e.msg.TS
	}
	if e.direction == "sent" {
		h.sender, h.you = "you", true
		h.to = m.sentTo(e)
		return h
	}
	h.sender, h.machine = m.senderParts(e.msg)
	h.person, h.slot = m.senderLook(e.msg)
	h.to = m.receivedTo(e)
	return h
}

// senderParts is who wrote a received message and the machine it came
// from, "" for this one: "builder" on "bob-sandbox", not "builder@bob-sandbox".
func (m *Model) senderParts(msg protocol.Message) (string, string) {
	r := cameFrom(msg)
	if r == nil {
		return msg.From, ""
	}
	machine := m.machineName(r)
	switch {
	case r.Author != "":
		return relayedAuthor(r), machine
	case msg.From == protocol.OperatorID:
		return "their person", machine
	}
	return msg.From, machine
}

// senderLook is how a received message's sender is drawn: another
// machine's person in the blue of "you", an agent in its slot's colour.
func (m *Model) senderLook(msg protocol.Message) (person bool, slot int) {
	id := entrySenderID(msg)
	return id == "", m.idSlot(id)
}

// forEveryoneHere: the message is to everyone in the open conversation,
// so its header names no recipient (§5); All always names it.
func (m *Model) forEveryoneHere(e *entry) bool {
	sel := m.conv.selected
	switch {
	case sel.common():
		return false
	case sel.isRoom():
		return sel.room == e.msg.Room && len(e.msg.Mentions) == 0
	}
	return true // an agent's or a group's own conversation is with them only
}

// sentTo is the recipient of a message this side sent, or "".
func (m *Model) sentTo(e *entry) string {
	if m.forEveryoneHere(e) {
		return ""
	}
	if len(e.msg.Mentions) > 0 {
		return m.mentionedTo(e)
	}
	return recipientsLabel(e.msg)
}

// receivedTo is the recipient of a received message, or "".
func (m *Model) receivedTo(e *entry) string {
	if m.forEveryoneHere(e) {
		return ""
	}
	if len(e.msg.Mentions) > 0 {
		return m.mentionedTo(e)
	}
	to := receivedAudience(e.msg)
	if note := m.thereNote(e.msg); note != "" {
		to += mutedStyle.Render(note)
	}
	return to
}

// mentionedTo names the agents a room message addressed, each as it reads
// in the room.
func (m *Model) mentionedTo(e *entry) string {
	note := m.addressedIn(roomKey(e.msg.Room), e.msg.Mentions)
	return strings.TrimPrefix(note, " · addressed ")
}

// numberCommands take a message's number; while one is typed, headers show it.
var numberCommands = map[string]bool{"reply": true, "r": true, "ack": true, "copy": true, "claims": true, "stages": true, "diagram": true}

// numbersShown: the command line holds a command that takes #n (§5).
func (m *Model) numbersShown() bool {
	if m.compose.cmd == nil {
		return false
	}
	name, _, _ := strings.Cut(strings.TrimSpace(m.compose.cmd.input.Value()), " ")
	return numberCommands[name]
}

// receivedAudience names who a received message went to: everyone for an
// agent's public "*" (v7), otherwise the operator.
func receivedAudience(msg protocol.Message) string {
	switch {
	case pairedGroup(msg):
		return pairedAudience(msg) // several here, never everyone
	case msg.To == protocol.Broadcast:
		return roomAudience(msg)
	}
	return youStyle.UnsetBold().Render("you")
}

func recipientsLabel(msg protocol.Message) string {
	switch {
	case msg.To == protocol.Broadcast:
		return roomAudience(msg)
	case len(msg.Group) > 0:
		ids := make([]string, len(msg.Group))
		for i, id := range msg.Group {
			ids[i] = safe(id)
		}
		return strings.Join(ids, ", ") // a recipient is regular weight; only the sender is bold (§5)
	}
	return safe(msg.To)
}

// replyLabel names the message e replies to when it is loaded; the ID is
// a claim by the sender either way.
func (m *Model) replyLabel(e *entry) string {
	return ansi.Strip(m.replyLine(e, 200))[len("↳ "):]
}

// replyLine is "↳ who: first line" of the message e answers (§5), or
// "↳ an earlier message" when it isn't loaded here.
func (m *Model) replyLine(e *entry, width int) string {
	parent := m.timeline.entries[e.msg.InReplyTo]
	if parent == nil {
		return replyRow("", "", false, width)
	}
	return replyRow(m.entryAuthor(parent), payloadText(parent.msg.Payload), true, width)
}

// entryAuthor is who wrote an entry, as a reply names them.
func (m *Model) entryAuthor(e *entry) string {
	if e.direction == "sent" {
		return "you"
	}
	from, _ := m.senderParts(e.msg)
	return safe(from)
}

// entryGroup is what decides whether e shares the header of the message
// before it (§5).
// It compares the raw fields a header is drawn from, so it costs nothing
// to draw.
func (m *Model) entryGroup(e *entry) msgGroup {
	to := e.msg.To + "/" + e.msg.Room + "/" + strings.Join(e.msg.Group, ",") + "/" + strings.Join(e.msg.Mentions, ",")
	g := msgGroup{sender: e.direction + "/" + e.msg.From, to: to, reply: e.msg.InReplyTo != ""}
	if e.msg.TS != nil {
		g.at = *e.msg.TS
	}
	if r := cameFrom(e.msg); r != nil {
		g.machine = r.Contact + "/" + r.Author
	}
	if e.direction == "received" {
		g.ack = m.ackState(e)
	}
	return g
}

// grouped reports whether next drops its header after prev (§5). While a
// command takes a message number every message keeps its header, where
// the number shows.
func (m *Model) grouped(prev, next msgGroup) bool {
	return !m.numbersShown() && prev.continues(next)
}

// dayChange is the day row above next: "Yesterday" or "18 Dec" when it is
// the first message of an earlier day than today, and "Today" when today's
// messages follow an earlier day's.
func (m *Model) dayChange(prev, next msgGroup, now time.Time) string {
	if next.at.IsZero() || (!prev.at.IsZero() && sameDay(prev.at.Local(), next.at.Local())) {
		return ""
	}
	day := dayRow(next.at, now)
	if day == "" && !prev.at.IsZero() {
		day = "Today"
	}
	return day
}

// quoteStart is the first line of text, cut near 50 characters, quoted
// (#673): what the reply answers, not a bare number.
func quoteStart(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = ansi.Strip(safe(line))
	if ansi.StringWidth(line) > 50 {
		line = ansi.Truncate(line, 49, "") + "…"
	}
	return "\"" + line + "\""
}

// Acknowledgment states of a received message, as shown on its row.
const (
	AckNeeded   = "needs ack"
	AckQueued   = "ack queued"
	AckDone     = "acknowledged"
	ackMarkWarn = "○ "
	ackMarkWait = "◐ "
	ackMarkDone = "● "
)

// ackState is the one acknowledgment state a received message is in. An
// acknowledgment counts as queued from the operator's /ack until the broker
// confirms it, whether it waits for the receipt or is already on the wire.
func (m *Model) ackState(e *entry) string {
	id := e.msg.MessageID
	switch {
	case e.operatorStage == protocol.StageAgentAcknowledged:
		return AckDone
	case m.inbox.queuedAcks[id] != nil, m.requested(kindAck, id):
		return AckQueued
	}
	return AckNeeded
}

// ackMark styles the state as one distinct mark per message.
func (m *Model) ackMark(e *entry) string {
	if m.ackState(e) == AckQueued {
		return queueStyle.Render(ackMarkWait + AckQueued + m.inbox.queuedAcks[e.msg.MessageID].note())
	}
	return "" // needing an ack is the gutter's; acknowledged needs no line (#673)
}

// receivedStatus is the mark, then anything that needs attention: a content
// conflict or a receipt the broker hasn't confirmed after a failure. The
// happy path (receipt pending or confirmed) shows nothing more.
func (m *Model) receivedStatus(e *entry) string {
	var notes []string
	if e.conflict {
		notes = append(notes, "CONFLICT: content changed under this ID")
	}
	if e.receipt == ReceiptFailed {
		notes = append(notes, "receipt failed, retrying")
	}
	mark, text := m.ackMark(e), strings.Join(notes, " · ")
	switch {
	case text == "":
		return mark
	case mark == "":
		return mutedStyle.Render(text)
	}
	return mark + mutedStyle.Render(" · "+text)
}

// sentStatus is a sent message's state in the words of §6, then any
// claims on it, muted, after the state.
func (m *Model) sentStatus(e *entry) string {
	state := m.seenState(e).render()
	if e.conflict {
		state = joinMuted(redStyle.Render("CONFLICT: content changed under this ID"), state)
	}
	if e.stagesTruncated {
		state = joinMuted(state, mutedStyle.Render(fmt.Sprintf("more: /stages #%d", e.msg.Seq)))
	}
	if state == "" {
		state = mutedStyle.Render("sent")
	}
	return joinMuted(state, m.tookWords(e))
}

// joinMuted joins the parts that aren't empty with a muted " · ".
func joinMuted(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, mutedStyle.Render(" · "))
}

// tookWords are the claims on a sent message, muted: "claude-1 took it ·
// done" for the answer alone, else who has which part: "codex-1:
// acceptance tests · claude-1: answer (done)"; none for a released one.
// Who came second to a part stands beside the one who has it.
func (m *Model) tookWords(e *entry) string {
	words := partWords(partsOf(m.claimsOf(e), func(c protocol.Claim) string { return m.claimantIn(e, c) }))
	for i, w := range words {
		words[i] = mutedStyle.Render(w)
	}
	return joinMuted(words...)
}

// partWords words a message's parts, unstyled.
func partWords(parts []claimedPart) []string {
	var words []string
	rest := parts
	if onlyAnswer(parts) {
		words, rest = tookIt(parts[0]), parts[1:]
	}
	for _, p := range rest {
		words = append(words, p.words(parts))
	}
	return words
}

// onlyAnswer: one agent has a part of the message, and it is the answer.
// Holders come first in parts.
func onlyAnswer(parts []claimedPart) bool {
	holders := slices.DeleteFunc(slices.Clone(parts), func(p claimedPart) bool { return p.aside })
	return len(holders) == 1 && tookAnswer(holders[0].Claim)
}

// claimedPart is a part of a message: the claim that has it, by whom,
// and who else claimed it since.
type claimedPart struct {
	protocol.Claim
	by   string
	also []string
	// aside is a claim that came second and is done: finished work beside
	// whoever has the part, if anybody does.
	aside bool
}

// partsOf are the parts of a message somebody has, as sorted, with each
// claimant's name by by.
func partsOf(claims []protocol.Claim, by func(protocol.Claim) string) []claimedPart {
	var parts []claimedPart
	var late []protocol.Claim
	for _, c := range claims {
		switch {
		case c.State == protocol.ClaimReleased:
		case c.Unconfirmed:
			late = append(late, c)
		default:
			parts = append(parts, claimedPart{Claim: c, by: by(c)})
		}
	}
	holders := len(parts)
	for _, c := range late {
		if c.State == protocol.ClaimDone {
			parts = append(parts, claimedPart{Claim: c, by: by(c), aside: true})
			continue
		}
		i := slices.IndexFunc(parts[:holders], func(p claimedPart) bool { return p.Task == c.Task && p.Role == c.Role })
		if i >= 0 {
			parts[i].also = append(parts[i].also, by(c))
		}
	}
	return parts
}

// claimantIn is who a claim on e is by, the machine named where the name
// alone could be somebody else in e's room.
func (m *Model) claimantIn(e *entry, c protocol.Claim) string {
	if c.Remote != nil {
		return m.claimant(c)
	}
	return m.nameIn(e, c.AgentID)
}

// nameIn is an agent here as e's room names it: with "here" when a guest
// in the room, or with a part of the message, has the same name.
func (m *Model) nameIn(e *entry, id string) string {
	guest := slices.ContainsFunc(m.claimsOf(e), func(c protocol.Claim) bool { return c.Remote != nil && c.AgentID == id })
	if guest || m.namesakeIn(e.msg.Room, id) {
		return safe(id) + "@" + hereScope
	}
	return safe(id)
}

// namesakeIn: a paired machine's agent of that name is in the room.
func (m *Model) namesakeIn(room, id string) bool {
	return slices.ContainsFunc(m.roomInfo(room).RemoteMembers, func(r protocol.RoomRemoteMember) bool { return r.Agent == id })
}

// tookAnswer: the claim is on the message's reply, as its owner.
func tookAnswer(c protocol.Claim) bool {
	return c.Task == protocol.TaskReply && c.Role != protocol.RoleReviewer
}

// tookIt is the answer alone: who took it, then that it is done, or who
// took it too.
func tookIt(p claimedPart) []string {
	words := []string{p.by + " took it"}
	switch {
	case p.State == protocol.ClaimDone:
		words = append(words, "done")
	case len(p.also) > 0:
		words = append(words, andWords(p.also)+keptSpace+"too")
	}
	return words
}

// words is one agent and its part, among all parts. A review names what it
// reviews only when the message has several. A line break never parts the
// name from its part's first word, nor "(done)" from the last.
func (p claimedPart) words(all []claimedPart) string {
	part := strings.ReplaceAll(safe(p.Task), "-", " ")
	if p.Task == protocol.TaskReply {
		part = "answer"
	}
	if p.Role == protocol.RoleReviewer {
		part = reviewWords(p.Claim, part, slices.ContainsFunc(all, func(o claimedPart) bool { return o.Task != p.Task }))
	}
	switch {
	case p.State == protocol.ClaimDone:
		part += keptSpace + "(done)"
	case len(p.also) > 0:
		part += " (" + andWords(p.also) + " took it too)"
	}
	return keptName(p.by) + ":" + keptSpace + part
}

// keptName is a name no line break parts.
func keptName(name string) string { return strings.ReplaceAll(name, "-", keptHyphen) }

// andWords names everyone: "a", "a and b", "a, b and c".
func andWords(names []string) string {
	kept := make([]string, len(names))
	for i, n := range names {
		kept[i] = keptName(n)
	}
	last := len(kept) - 1
	if last < 1 {
		return strings.Join(kept, "")
	}
	return strings.Join(kept[:last], ", ") + " and " + kept[last]
}

func reviewWords(c protocol.Claim, part string, several bool) string {
	switch {
	case !several:
		return "review"
	case c.Task == protocol.TaskReply:
		return "review of the " + part
	}
	return "review of " + part
}

// keptSpace and keptHyphen are where a status line doesn't break; plainBreaks
// makes them an ordinary space and hyphen again once it is wrapped.
const keptSpace, keptHyphen = "\u00a0", "\u2011"

var plainBreaks = strings.NewReplacer(keptSpace, " ", keptHyphen, "-")

// seenState is a sent message's state with everyone named as its room does.
// A guest with a part of it has seen it, though its machine tells of the
// claim alone.
func (m *Model) seenState(e *entry) msgState {
	stages := slices.Clone(e.view().Stages)
	for i := range stages {
		stages[i].AgentID = m.nameIn(e, stages[i].AgentID)
	}
	s := stagesState(stages)
	for _, who := range slices.Concat(m.readersThere(e), m.claimantsThere(e)) {
		s.sawToo(who)
	}
	return s
}

// readersThere are the paired machines' agents that acknowledged e.
func (m *Model) readersThere(e *entry) []string {
	var names []string
	for _, r := range e.remoteSeen {
		if m.stillPaired(r) {
			names = append(names, m.guestName(r.AgentID, r.Workspace))
		}
	}
	return names
}

// claimantsThere are the paired machines' agents that claimed a part of e:
// they saw it too.
func (m *Model) claimantsThere(e *entry) []string {
	var names []string
	for _, c := range m.claimsOf(e) {
		if c.Remote != nil {
			names = append(names, m.claimant(c))
		}
	}
	return names
}

// stillPaired: the reader's machine is paired, as it was when it read. A
// message loaded earlier can still list one that no longer is. The broker
// lists only paired ones, so a machine missing from a partial contact list
// stays.
func (m *Model) stillPaired(r protocol.RemoteReader) bool {
	c, known := m.contact(r.Workspace)
	if !known {
		return m.contactsPartial()
	}
	return c.UnpairedAt == nil && c.PairingEpoch == r.PairingEpoch
}

// contactsPartial: contacts may exist that the chat hasn't listed.
func (m *Model) contactsPartial() bool {
	s := m.pairing.snapshot
	return s == nil || s.ContactsTruncated
}

// sawToo adds one more to those who saw the message, once.
func (s *msgState) sawToo(who string) {
	if !slices.Contains(s.seen, who) {
		s.seen = append(s.seen, who)
	}
}

// stagesState is a local message's state: acknowledged is seen, received
// by the agent's adapter is delivered, accepted but not yet received waits
// for the agent. Seen needs a real acknowledgment, never a delivery.
func stagesState(stages []protocol.RecipientStage) msgState {
	s := msgState{several: len(stages) > 1}
	var waiting []string
	for _, st := range stages {
		who := safe(st.AgentID)
		switch st.Stage {
		case protocol.StageAgentAcknowledged:
			s.seen = append(s.seen, who)
		case protocol.StageAdapterReceived:
			s.delivered = append(s.delivered, who)
		default:
			waiting = append(waiting, who)
		}
	}
	if len(waiting) > 0 {
		s.queued = "waits for " + strings.Join(waiting, ", ")
	}
	return s
}

// note says why a queued ack is suspended, if it is; an ack on the wire has
// no queue entry and no note.
func (q *queuedAck) note() string {
	if q == nil || q.suspended == "" {
		return ""
	}
	return " (suspended: " + q.suspended + ")"
}

// roomAudience names a "*" message's audience: a room, or everyone.
func roomAudience(msg protocol.Message) string {
	if msg.Room != "" {
		return "#" + safe(msg.Room)
	}
	return "everyone"
}
