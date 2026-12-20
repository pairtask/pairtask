package chat

import (
	"fmt"
	"strconv"
	"strings"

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
	bullet indent = "  · "
)

// transcriptWidth is the width entries are laid out at.
func (m *Model) transcriptWidth() int {
	return max(minWidth, m.width)
}

// transcript lays out every visible entry at the current width.
func (m *Model) transcript() []renderLine {
	var lines []renderLine
	for _, e := range m.timeline.order {
		if e.msg.Seq <= m.cutoff || !m.inView(e, m.conv.selected) {
			continue
		}
		lines = append(lines, m.entryLines(e)...)
	}
	for _, text := range m.cardLines(m.conv.selected) {
		lines = append(lines, renderLine{text: text}) // what the operator just did, below the messages (#305)
	}
	if len(lines) > 0 && m.layout().transcript >= roomyTranscript {
		lines = append(lines, renderLine{}) // a row between the last message and the composer (#673)
	}
	return lines
}

// roomyTranscript is the least transcript height that spares a blank row
// above the composer.
const roomyTranscript = 12

// readingWidth is the width messages wrap at: the pane's, at most 100
// columns, so a wide pane keeps lines short enough to read (#673).
func (m *Model) readingWidth() int { return min(m.transcriptWidth(), 100) }

// entryLines lays out one entry as logical lines, each wrapped to the width.
func (m *Model) entryLines(e *entry) []renderLine {
	width := m.readingWidth()
	b := lineBuilder{id: e.msg.MessageID, seq: e.msg.Seq, renders: e.drawingsFor()}
	b.add([]string{""}, flush)
	b.addRows(e.headerAt(headerKey{width - gutterWidth, m.conv.selected.isRoom()}, m.entryHeader))
	if e.msg.InReplyTo != "" {
		b.add([]string{m.replyLine(e)}, body)
	}
	if e.omitted {
		b.add([]string{mutedStyle.Render("[text not available: this message exceeds the history page size]")}, body)
	} else {
		b.addLaidOut(e.bodyAt(width, m.links))
	}
	b.addRows(m.claimLines(e, width))
	if status := m.statusText(e); status != "" {
		b.addRows(e.statusAt(status, width))
	}
	if e.gapBelow {
		b.add([]string{warnStyle.Render("── older messages may be missing here · /history loads them ──")}, body)
	}
	return withGutter(b.lines, m.gutterMark(e))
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
	e.body = &bodyLayout{hash: e.hash, width: width, links: links, lines: b.lines, srcs: b.src}
	return e.body
}

// headerKey is what an entry's header depends on besides the message's
// own fields, which don't change: the width, and whether it is drawn in a
// room's own tab, which leaves the room out (#673).
type headerKey struct {
	width  int
	inRoom bool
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
	e.status = &statusLayout{text: text, width: width, parts: statusLines(e, text, width)}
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

// statusLines wraps the delivery state; a sent message's is muted.
func statusLines(e *entry, text string, width int) []renderLine {
	return wrappedRows(text, wrap(text, width-len(body)), body) // the text comes styled
}

func styled(parts []string, style lipgloss.Style) []string {
	for i, p := range parts {
		parts[i] = style.Render(p)
	}
	return parts
}

func (m *Model) entryHeader(e *entry) []renderLine {
	width := m.readingWidth() - gutterWidth
	stamp := ""
	if e.msg.TS != nil {
		stamp = e.msg.TS.Local().Format("15:04") + "  "
	}
	left := mutedStyle.Render(stamp) + m.headerWho(e)
	seq := mutedStyle.Render(fmt.Sprintf("#%d", e.msg.Seq))
	gap := width - ansi.StringWidth(left) - ansi.StringWidth(seq)
	if gap >= 2 {
		return []renderLine{{text: left + strings.Repeat(" ", gap) + seq}}
	}
	// Narrow: the number leads, and a long sender wraps instead of being cut.
	text := seq + "  " + left
	return wrappedRows(text, wrap(text, width), flush)
}

// headerWho is the sender, and who it went to unless that is the room
// whose tab this is; a received message's origin follows, dim, as a word
// (#673): "claude-1  agent".
func (m *Model) headerWho(e *entry) string {
	inRoom := m.conv.selected.isRoom() && m.conv.selected.room == e.msg.Room
	addressed := mutedStyle.Render(m.addressedIn(roomKey(e.msg.Room), e.msg.Mentions))
	if e.direction == "sent" {
		if inRoom {
			return youStyle.Render("you") + addressed
		}
		return youStyle.Render("you") + " → " + recipientsLabel(e.msg) + addressed
	}
	from := m.senderName(e.msg)
	who := agentStyle(from).Render(safe(from))
	if !inRoom {
		who += " → " + receivedAudience(e.msg)
	}
	return who + mutedStyle.Render(m.thereNote(e.msg)) + addressed + mutedStyle.Render("  "+protocol.DisplayOrigin(e.msg.Origin))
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
	return youStyle.Render("you")
}

func recipientsLabel(msg protocol.Message) string {
	switch {
	case msg.To == protocol.Broadcast:
		return roomAudience(msg)
	case len(msg.Group) > 0:
		ids := make([]string, len(msg.Group))
		for i, id := range msg.Group {
			ids[i] = agentStyle(id).Render(safe(id))
		}
		return strings.Join(ids, ", ")
	}
	return agentStyle(msg.To).Render(safe(msg.To))
}

// replyLabel names the message e replies to by number when it is loaded; the
// ID is a claim by the sender either way.
func (m *Model) replyLabel(e *entry) string {
	return ansi.Strip(m.replyLine(e))[len("↳ "):]
}

// replyLine is "↳ re AUTHOR "start of what it answers"", the author in
// their header colour (#673); a parent not loaded here is named by its ID.
func (m *Model) replyLine(e *entry) string {
	id := e.msg.InReplyTo
	parent := m.timeline.entries[id]
	if parent == nil {
		return mutedStyle.Render("↳ re " + strconv.Quote(safe(id)) + " (claim)")
	}
	return mutedStyle.Render("↳ re ") + m.entryAuthor(parent) + mutedStyle.Render(" "+quoteStart(payloadText(parent.msg.Payload)))
}

// entryAuthor is who wrote an entry, styled as a header names them.
func (m *Model) entryAuthor(e *entry) string {
	if e.direction == "sent" {
		return youStyle.UnsetBold().Render("you")
	}
	from := m.senderName(e.msg)
	return agentStyle(from).UnsetBold().Render(safe(from))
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

func (m *Model) sentStatus(e *entry) string {
	const separator = " · "
	var parts []string
	if e.conflict {
		parts = append(parts, "CONFLICT: content changed under this ID")
	}
	parts = append(parts, stageWords(e.view().Stages)...)
	if e.stagesTruncated {
		parts = append(parts, fmt.Sprintf("more: /stages #%d", e.msg.Seq))
	}
	text := strings.Join(parts, separator)
	took := m.tookWords(e)
	switch {
	case took == "" && text == "":
		return mutedStyle.Render("sent")
	case took == "":
		return mutedStyle.Render(text)
	case text == "":
		return took
	}
	return took + mutedStyle.Render(separator+text)
}

// tookWords are the claims on a sent message as receipts (#673):
// "✓ claude-1 took it · done"; none for a released one.
func (m *Model) tookWords(e *entry) string {
	var took []string
	for _, c := range m.claimsOf(e) {
		if c.State == protocol.ClaimReleased {
			continue
		}
		word := safe(c.AgentID) + " took it"
		if c.State == protocol.ClaimDone {
			word += " · done"
		}
		took = append(took, doneStyle.Render("✓")+mutedStyle.Render(" "+word))
	}
	return strings.Join(took, mutedStyle.Render(", "))
}

// stageWords say who saw a sent message, and who has it without having
// acknowledged it yet: "seen by claude-1, codex-1", "delivered to x".
func stageWords(stages []protocol.RecipientStage) []string {
	var seen, delivered []string
	for _, st := range stages {
		if st.Stage == protocol.StageAgentAcknowledged {
			seen = append(seen, safe(st.AgentID))
			continue
		}
		delivered = append(delivered, safe(st.AgentID)+" "+stageLabel(st.Stage))
	}
	var words []string
	if len(seen) > 0 {
		words = append(words, "seen by "+strings.Join(seen, ", "))
	}
	if len(delivered) > 0 {
		words = append(words, strings.Join(delivered, ", "))
	}
	return words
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
