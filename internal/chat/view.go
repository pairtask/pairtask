package chat

import (
	"fmt"
	"github.com/pairtask/pairtask/internal/protocol"
	"hash/fnv"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Palette: a quieter 256-colour text palette, and bands (header, footer,
// selection) that set both foreground and background so their contrast does
// not depend on the terminal theme; a selection is a dark blue band with
// light text, never reverse video over faint text.
var (
	titleStyle = lipgloss.NewStyle().Bold(true)
	mutedStyle = lipgloss.NewStyle().Faint(true)
	warnStyle  = lipgloss.NewStyle().Bold(true)
	errStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("167")).Bold(true) // soft red
	youStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("110")).Bold(true) // steel blue
	pickStyle  = lipgloss.NewStyle().Background(lipgloss.Color("24")).Foreground(lipgloss.Color("255"))
	needStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("179")).Bold(true) // gold
	queueStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("179"))
	doneStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("108")) // sage
	agentHues  = []string{"73", "108", "139", "173", "110", "179", "150", "140", "174", "109"}
	// The header and footer are slate bands; the audience divider names where
	// the draft goes, everyone in the warning colour so a broadcast is never a
	// surprise.
	bandStyle     = lipgloss.NewStyle().Background(lipgloss.Color("237")).Foreground(lipgloss.Color("252"))
	bandTitle     = bandStyle.Bold(true)
	bandMuted     = bandStyle.Foreground(lipgloss.Color("248"))
	bandCmd       = bandStyle.Foreground(lipgloss.Color("73"))
	bandWarn      = bandStyle.Foreground(lipgloss.Color("214")).Bold(true)
	bandCut       = bandStyle.Foreground(lipgloss.Color("#D9A441")) // the nav's sync-cut yellow
	everyoneStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("179")).Bold(true)
	ruleStyle     = lipgloss.NewStyle().Faint(true)
	// A paired workspace's tab is a slate band, apart from the local tabs
	// and from the selection.
	pairedTab   = bandStyle
	pairedBadge = bandWarn
)

const (
	chatTitle   = "pairtask operator chat"
	keyReminder = "Enter send · / commands · F1 help"
	rule        = "─"
)

// Minimum terminal size; below it the chat shows a notice and won't send.
const (
	minWidth  = 20
	minHeight = 4
	pickerMax = 6
)

func agentStyle(id string) lipgloss.Style {
	h := fnv.New32a()
	h.Write([]byte(id))
	return lipgloss.NewStyle().Foreground(lipgloss.Color(agentHues[h.Sum32()%uint32(len(agentHues))])).Bold(true)
}

func (m *Model) tooSmall() bool {
	return m.width < minWidth || m.height < minHeight
}

// View renders the whole screen on the alternate screen: every view sets it,
// so frames never scroll into the terminal's own history.
func (m *Model) View() tea.View {
	m.markShown()
	view := tea.NewView(m.screen())
	view.AltScreen = true
	// Wheel events scroll the transcript; terminals then need Shift (Option
	// on macOS) held for native text selection, and /copy stays the
	// clipboard path.
	view.MouseMode = tea.MouseModeCellMotion
	return view
}

func (m *Model) screen() string {
	if m.tooSmall() {
		return fitLines("terminal too small", m.width)
	}
	l := m.layout()
	var rows []string
	if l.header {
		rows = append(rows, m.titleBand())
	}
	if l.bar > 0 {
		rows = append(rows, m.barLines(l.bar)...)
	}
	if l.agentStatus {
		rows = append(rows, m.statusRow())
	}
	if l.divider {
		rows = append(rows, m.rule())
	}
	rows = append(rows, rowTexts(m.mainArea(l))...)
	rows = append(rows, m.audienceDivider(l.boxed))
	rows = append(rows, m.composerRows(l)...)
	if l.boxed {
		rows = append(rows, m.boxBottom())
	}
	rows = append(rows, m.pickerRows(l)...)
	rows = append(rows, m.footer())
	screen := fitLines(strings.Join(rows, "\n"), m.width)
	if !m.sidebarShown() {
		return m.withSelection(screen)
	}
	return m.withSelection(strings.Join(m.withSidebar(strings.Split(screen, "\n")), "\n"))
}

// entryRows is what the newest message needs to show its header, the first
// line of its text and its acknowledgment mark; a longer text wraps past it.
const entryRows = 3

// frameLayout is how many rows each part gets. The audience divider, one
// composer row and the footer come first, then transcript rows for one
// message, which outrank every decoration, then the title band, the conversation bar, the
// rule under it, the box's bottom edge, more composer rows and the picker;
// the transcript takes the rest.
type frameLayout struct {
	header, divider, boxed bool
	bar                    int  // conversation bar rows, at most barMaxRows
	agentStatus            bool // the open conversation's agent status row
	transcript             int
	picker, composer       int
}

func (m *Model) layout() frameLayout {
	l := frameLayout{composer: 1}
	rest := m.height - 3                        // audience divider + one composer row + footer
	l.transcript = max(0, min(entryRows, rest)) // the newest message before any decoration
	rest -= l.transcript
	rest = m.layoutTop(&l, rest)
	rest = m.layoutBottom(&l, rest)
	l.transcript += max(0, rest)
	return l
}

// layoutTop allocates the title band, the conversation bar and the rule
// under the bar, in that order.
func (m *Model) layoutTop(l *frameLayout, rest int) int {
	if rest > 0 {
		l.header, rest = true, rest-1
	}
	if rest > 0 && !m.sidebarShown() {
		l.bar, rest = 1, rest-1 // the sidebar lists the conversations instead
	}
	if rest > 0 {
		l.divider, rest = true, rest-1
	}
	if _, ok := m.selectedStatus(); ok && rest > 0 {
		l.agentStatus, rest = true, rest-1
	}
	if l.bar > 0 {
		// Extra bar rows come after every single-row decoration.
		extra := min(rest, m.barNeed()-1)
		l.bar, rest = l.bar+max(0, extra), rest-max(0, extra)
	}
	return rest
}

// layoutBottom allocates the box's bottom edge, the extra composer rows and
// the picker. The box needs the width for its edges too.
func (m *Model) layoutBottom(l *frameLayout, rest int) int {
	if rest > 0 && m.width >= boxMinWidth {
		l.boxed, rest = true, rest-1
	}
	want := m.compose.editor.Height() - 1
	if m.compose.cmd != nil {
		want = 0
	}
	extra := max(0, min(want, rest-2))
	l.composer += extra
	rest -= extra
	if p := m.compose.picker; p != nil {
		l.picker = min(len(p.items), pickerMax, max(0, rest-1))
		rest -= l.picker
	}
	return rest
}

// titleBand is one colour band across the width with the title alone; the
// facts live in the footer, where the eye is while typing.
func (m *Model) titleBand() string {
	if m.conv.selected.isRoom() {
		return m.roomBar()
	}
	if m.conv.selected.isHosted() {
		return m.hostedBar()
	}
	if m.conv.selected.common() {
		return m.allBar()
	}
	title := chatTitle
	if m.width < 52 {
		title = "operator chat"
	}
	return bandTitle.Render(title) + bandStyle.Render(strings.Repeat(" ", max(0, m.width-ansi.StringWidth(title))))
}

// allBar is the All tab's band, shaped as a room's (#673): its name, then
// dim what it holds, cut to the width.
func (m *Model) allBar() string {
	text := bandTitle.Render("All") + bandMuted.Render("   every room and direct message")
	text = ansi.Truncate(text, m.width, "…")
	return text + bandStyle.Render(strings.Repeat(" ", max(0, m.width-ansi.StringWidth(text))))
}

// roomBar is a room tab's top band (#673): the room, who is in it, and at
// the right the command that lists every member, all cut to the width.
func (m *Model) roomBar() string {
	r := m.roomInfo(m.conv.selected.room)
	left := bandTitle.Render("# "+safe(m.conv.selected.room)) + bandMuted.Render("   "+strings.Join(m.roomMemberNames(r), " · "))
	hint := bandCmd.Render("/rooms")
	used := ansi.StringWidth(left)
	if gap := m.width - used - ansi.StringWidth(hint); gap >= 2 {
		return left + bandStyle.Render(strings.Repeat(" ", gap)) + hint
	}
	left = ansi.Truncate(left, m.width, "…")
	return left + bandStyle.Render(strings.Repeat(" ", max(0, m.width-ansi.StringWidth(left))))
}

// hostedBar is a room on a paired machine's band: its name, then its
// machine, yellow with the reason while that machine's sync is cut (#673).
func (m *Model) hostedBar() string {
	host, cut := m.roomHost(m.conv.selected)
	left := bandTitle.Render("# "+safe(m.conv.selected.room)) + bandMuted.Render("   "+host)
	if cut {
		left = bandTitle.Render("# "+safe(m.conv.selected.room)) + bandCut.Render("   "+host+" · sync cut")
	}
	left = ansi.Truncate(left, m.width, "…")
	return left + bandStyle.Render(strings.Repeat(" ", max(0, m.width-ansi.StringWidth(left))))
}

// roomMemberNames are a room's members as its bar names them: agents here,
// paired machines' agents as agent@machine, people, then you.
func (m *Model) roomMemberNames(r protocol.RoomInfo) []string {
	names := make([]string, 0, len(r.Members)+len(r.RemoteMembers)+len(r.People)+2)
	for _, id := range r.Members {
		names = append(names, safe(id))
	}
	if r.MembersTruncated {
		names = append(names, fmt.Sprintf("+%d more", r.MembersTotal-len(r.Members)))
	}
	agents := remoteAgents(r.RemoteMembers)
	owners := labelOwners(agents)
	for _, a := range agents {
		names = append(names, safe(a.agent+"@"+a.barLabel(owners)))
	}
	return append(append(names, m.peopleNames(r)...), "you")
}

// footer is the colour band under the input. Its parts come in priority
// order while they fit: a status (a command's result or a refusal), the ack
// reminder with its bound warning, the connection facts, then the key
// reminder on the right unless a status replaced it.
func (m *Model) footer() string {
	status := m.statusLine()
	var parts []string
	if status != "" {
		parts = append(parts, bandTitle.Render(ansi.Truncate(status, m.width, "…")))
	}
	parts = append(parts, m.footerSections()...)
	if files := m.fileButton(); files != "" {
		width := m.width - ansi.StringWidth(files)
		left, used := fitParts(parts, max(0, width-2))
		return left + bandStyle.Render(strings.Repeat(" ", max(0, width-used))) + files
	}
	left, used := fitParts(parts, m.width)
	right, used := m.keyHint(status, used)
	return left + right + bandStyle.Render(strings.Repeat(" ", max(0, m.width-used)))
}

// footerSections are the reminders, the facts and the agents' summary; with
// /agents open, its counts and the connection instead (#673).
func (m *Model) footerSections() []string {
	if m.panel != nil && m.panel.kind == panelAgents {
		return m.agentsFooter()
	}
	reminders := m.reminders()
	facts := bandStyle.Render(m.facts())
	if len(reminders) > 0 {
		facts = sectionBreak + facts // what to act on, apart from the connection (#673)
	}
	parts := append(reminders, facts)
	if summary := m.statusSummary(); summary != "" {
		parts = append(parts, bandStyle.Render(summary)) // lowest priority: dropped first
	}
	return parts
}

// reminders are the footer's non-empty reminders, in priority order.
func (m *Model) reminders() []string {
	var parts []string
	for _, reminder := range []string{m.ackReminder(), m.contactAckReminder(), m.reviewReminder(), m.heldReminder(), m.updateReminder()} {
		if reminder != "" {
			parts = append(parts, reminder)
		}
	}
	return parts
}

// keyHint is the key reminder at the band's right edge when no status is
// shown and it fits, and the cells the band then uses.
func (m *Model) keyHint(status string, used int) (string, int) {
	if gap := m.width - used - ansi.StringWidth(keyReminder); gap >= 2 && status == "" {
		return bandStyle.Render(strings.Repeat(" ", gap) + keyReminder), m.width
	}
	return "", used
}

// fitParts joins the parts that fit in the width with " · ", in order; the
// first part is cut to the width rather than dropped. Returns the band and
// the cells it uses.
func fitParts(parts []string, width int) (string, int) {
	line, used := "", 0
	for _, part := range parts {
		joiner := " · "
		if rest, ok := strings.CutPrefix(part, sectionBreak); ok {
			part, joiner = rest, "  │  "
		}
		need := ansi.StringWidth(part)
		if line == "" && need > width {
			part, need = ansi.Truncate(part, width, "…"), width
		}
		if line != "" {
			need += ansi.StringWidth(joiner)
		}
		if used+need > width {
			continue
		}
		if line != "" {
			line += bandStyle.Render(joiner)
		}
		line, used = line+part, used+need
	}
	return line, used
}

// sectionBreak starts a footer part that a rule, not a dot, sets apart.
const sectionBreak = "\x00"

// facts is the connection state and the counts, shorter on narrow terminals.
func (m *Model) facts() string {
	conn := m.conn
	if m.conn == Connected && !m.baseline {
		conn = "syncing"
	}
	online, unread := len(m.agents.list), m.unreadIn(allKey)
	if m.panel != nil && m.panel.kind == panelAgents { // its counts precede the facts (#673)
		return m.agentsFacts(conn)
	}
	switch {
	case m.width >= 76:
		return fmt.Sprintf("%s · %d online · unread %d · inbox %d", conn, online, unread, m.inbox.pending)
	case m.width >= 52:
		return fmt.Sprintf("%s · %d online · %d unread", conn, online, unread)
	}
	return fmt.Sprintf("%s · %d on · %d new", conn, online, unread)
}

// agentsFacts are the facts under /agents, whose counts say who is online.
func (m *Model) agentsFacts(conn string) string {
	unread := m.unreadIn(allKey)
	switch {
	case m.width >= 76:
		return fmt.Sprintf("%s · unread %d · inbox %d", conn, unread, m.inbox.pending)
	case m.width >= 52:
		return fmt.Sprintf("%s · %d unread", conn, unread)
	}
	return fmt.Sprintf("%s · %d new", conn, unread)
}

// rule is the divider between the header and the transcript.
func (m *Model) rule() string {
	return ruleStyle.Render(strings.Repeat(rule, max(0, m.width)))
}

// mainArea is the transcript, or an open panel in its place.
func (m *Model) mainArea(l frameLayout) []renderLine {
	if l.transcript == 0 {
		return nil
	}
	var lines []renderLine
	switch {
	case m.panel != nil:
		lines = plainRows(m.panelRows(l.transcript))
	case m.conv.selected.isSpace():
		lines = m.spaceView(l.transcript)
	case m.conv.selected.isContact():
		lines = m.contactCard(m.conv.selected, l.transcript)
	default:
		lines = m.transcriptWindow(l.transcript)
	}
	if pad := l.transcript - len(lines); pad > 0 {
		if m.topPanel() { // /pair and /agents sit under the bar; spare rows go below (#673)
			return append(lines, make([]renderLine, pad)...)
		}
		lines = append(make([]renderLine, pad, l.transcript), lines...)
	}
	return lines
}

func (m *Model) pickerRows(l frameLayout) []string {
	p, n := m.compose.picker, l.picker
	if p == nil || n == 0 {
		return nil
	}
	start := max(0, min(p.selected-n+1, len(p.items)-n))
	var rows []string
	for i := start; i < min(start+n, len(p.items)); i++ {
		if i == p.selected {
			// The selected row is a band: plain text, explicit colours, no
			// faint help that a reverse-video highlight would wash out.
			label := ansi.Strip(m.pickerLabel(p, p.items[i]))
			rows = append(rows, pickStyle.Render(label+strings.Repeat(" ", max(0, m.width-ansi.StringWidth(label)))))
			continue
		}
		rows = append(rows, m.pickerLabel(p, p.items[i]))
	}
	return rows
}

func (m *Model) pickerLabel(p *picker, item string) string {
	switch p.kind {
	case PickerAgent:
		if label := m.modeLabel(item); label != "" {
			return label
		}
		return "  @" + safe(item) + m.agentPickNote(item)
	case PickerArgument:
		return m.argumentLabel(item)
	case PickerReview:
		return m.reviewLabel(item)
	}
	c := byName(item)
	return fmt.Sprintf("  /%s %s  %s", c.name, c.usage, mutedStyle.Render(c.help))
}

// composerRows renders the editor at the rows the layout gave it; on a small
// terminal that is fewer than it sized itself to. Inside the box each row
// gets the side edges and a cell of padding.
func (m *Model) composerRows(l frameLayout) []string {
	m.compose.setWidth(m.editorWidth(l.boxed))
	rows := m.inputRows(l.composer)
	if !l.boxed {
		return rows
	}
	for i, row := range rows {
		rows[i] = m.boxRow(row)
	}
	return rows
}

// inputRows is the command line, or the editor at the given height.
func (m *Model) inputRows(height int) []string {
	c := &m.compose
	if c.cmd != nil {
		return []string{m.commandLineRow()}
	}
	if c.editor.Height() != height {
		c.editor.SetHeight(height)
	}
	return strings.Split(c.editor.View(), "\n")
}

// commandLineRow renders the command line at the composer's width less the
// "/" prompt and the cursor cell, so a long command scrolls inside.
func (m *Model) commandLineRow() string {
	in := &m.compose.cmd.input
	if want := m.compose.width - 2; in.Width() != want {
		in.SetWidth(want)
		// The input re-places its window only when the cursor leaves it, so
		// a stale window survives a narrower width: anchor it at the end,
		// which always recomputes, then let the cursor pull it back.
		pos := in.Position()
		in.CursorEnd()
		in.SetCursor(pos)
	}
	return in.View()
}

// boxMinWidth is the narrowest terminal that gets the input box; below it
// the edges would cost too much of the line.
const boxMinWidth = 24

// editorWidth is the outer width the editor renders at: the window, less the
// box edges and padding when boxed.
func (m *Model) editorWidth(boxed bool) int {
	if boxed {
		return max(10, m.width-4)
	}
	return max(10, m.width)
}

// boxRow is one composer row between the box's side edges.
func (m *Model) boxRow(row string) string {
	inner := m.width - 4
	row = ansi.Truncate(row, inner, "")
	pad := strings.Repeat(" ", max(0, inner-ansi.StringWidth(row)))
	return ruleStyle.Render("│ ") + row + pad + ruleStyle.Render(" │")
}

// boxBottom closes the input box.
func (m *Model) boxBottom() string {
	return ruleStyle.Render("╰" + strings.Repeat(rule, max(0, m.width-2)) + "╯")
}

func (m *Model) statusLine() string {
	var parts []string
	if in := m.send.intent; in != nil && in.State != IntentAccepted {
		parts = append(parts, intentLine(in))
	}
	if m.timeline.paused {
		parts = append(parts, "capacity reached: receiving paused")
	}
	if m.status != "" {
		parts = append(parts, safe(m.status))
	}
	return strings.Join(parts, " · ")
}

func intentLine(in *intent) string {
	line := fmt.Sprintf("send %s: %s", shortID(in.ID), in.State)
	if len(in.Excluded) > 0 {
		quoted := make([]string, len(in.Excluded))
		for i, id := range in.Excluded {
			quoted[i] = strconv.Quote(id)
		}
		line += " (excluded: " + strings.Join(quoted, ", ") + ")"
	}
	if in.Detail != "" {
		line += " " + safe(in.Detail)
	}
	return line
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// hintText is the audience line as plain text: who the draft goes to, or why
// it can't be sent.
func (m *Model) hintText() string {
	if m.compose.cmd != nil {
		return m.commandHint()
	}
	if key := m.conv.selected; key.isContact() {
		return m.contactHint(key)
	}
	if m.conv.selected.isSpace() {
		return m.spaceHint()
	}
	a := m.resolveAudience()
	if a.err != "" {
		return "✗ " + a.err
	}
	text := m.audienceText(a) + m.collisionNote(a.mentions)
	if len(a.notSeen) > 0 {
		text += " (not seen: " + safe(strings.Join(a.notSeen, ", ")) + ")"
	}
	if m.compose.pasted {
		text += " · pasted text, mentions ignored"
	}
	return text
}

func (m *Model) audienceText(a audience) string {
	switch {
	case a.source == SourceReply && a.room != "":
		return fmt.Sprintf("reply to #%d → #%s · Esc cancels", m.compose.reply.seq, safe(a.room))
	case a.source == SourceReply:
		r := m.compose.reply
		return fmt.Sprintf("reply to #%d → %s · Esc cancels", r.seq, safe(r.sender))
	case a.room != "":
		return fmt.Sprintf("to #%s  %s", safe(a.room), memberCount(m.roomInfo(a.room))) + m.addressedIn(roomKey(a.room), a.mentions)
	case a.everyone:
		return fmt.Sprintf("to everyone (%d online%s)", len(m.agents.list), m.partialNote())
	}
	ids := make([]string, len(a.ids))
	for i, id := range a.ids {
		ids[i] = safe(id)
	}
	return "to " + strings.Join(ids, ", ") + addressedNote(a.mentions)
}

func (m *Model) partialNote() string {
	if m.agents.partial {
		return ", partial list"
	}
	return ""
}

// audienceDivider is the rule above the composer that names where the draft
// goes: "── to codex-1 ────" in that agent's colour, everyone in the warning
// colour, a blocking reason in the error colour. Boxed, it is the top edge:
// "╭─ to codex-1 ────╮".
func (m *Model) audienceDivider(boxed bool) string {
	segs := m.hintSegments()
	text := plainSegments(segs)
	limit := ansi.StringWidth(text)
	if boxed {
		limit = min(limit, max(0, m.width-6))
		text = ansi.Truncate(text, limit, "…")
	}
	label := renderSegments(segs, limit)
	if !boxed {
		fill := max(0, m.width-ansi.StringWidth(text)-4)
		return ruleStyle.Render(rule+rule+" ") + label + ruleStyle.Render(" "+strings.Repeat(rule, fill))
	}
	fill := max(0, m.width-ansi.StringWidth(text)-5)
	return ruleStyle.Render("╭"+rule+" ") + label + ruleStyle.Render(" "+strings.Repeat(rule, fill)+"╮")
}

// audienceStyle colours the audience label by what the draft would do.
func (m *Model) audienceStyle(text string) lipgloss.Style {
	if strings.HasPrefix(text, "✗") {
		return errStyle
	}
	if m.compose.cmd != nil {
		return titleStyle
	}
	a := m.resolveAudience()
	switch {
	case a.source == SourceReply:
		return agentStyle(m.compose.reply.sender)
	case a.everyone:
		return everyoneStyle
	case len(a.ids) > 0:
		return agentStyle(a.ids[0])
	}
	return titleStyle
}

// topPanel: the open panel is a screen that starts under the bar, as /pair
// and /agents do (#673), not one rising from the composer.
func (m *Model) topPanel() bool {
	return m.panel != nil && (m.panel.kind == panelPairing || m.panel.kind == panelAgents)
}
