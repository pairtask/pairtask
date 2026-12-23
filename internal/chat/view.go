package chat

import (
	"fmt"
	"github.com/pairtask/pairtask/internal/protocol"
	"slices"
	"strconv"
	"strings"
	"time"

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
	rule        = "─"
)

// Minimum terminal size; below it the chat shows a notice and won't send.
const (
	minWidth  = 20
	minHeight = 4
	pickerMax = 6
)

// agentStyle is a name in a message header: ink, bold. Names have no hue
// of their own (§1).
func agentStyle(string) lipgloss.Style {
	return titleStyle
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
		rows = append(rows, m.inset(m.titleBand()))
	}
	if l.bar > 0 {
		rows = append(rows, m.barLines(l.bar)...)
	}
	if l.agentStatus {
		rows = append(rows, m.inset(m.statusRow()))
	}
	if l.divider {
		rows = append(rows, m.rule())
	}
	rows = append(rows, rowTexts(m.mainArea(l))...)
	rows = append(rows, m.noticeRows(l.noticeOver + l.notice)[l.noticeOver:]...)
	if l.composerRule {
		rows = append(rows, m.rule())
	}
	rows = append(rows, m.inset(m.audienceDivider()))
	for _, row := range m.composerRows(l) {
		rows = append(rows, m.inset(row))
	}
	rows = append(rows, m.pickerRows(l)...)
	rows = append(rows, m.inset(m.footer()))
	screen := fitLines(strings.Join(rows, "\n"), m.width)
	if !m.sidebarShown() {
		return m.withSelection(screen)
	}
	return m.withSelection(strings.Join(m.withSidebar(strings.Split(screen, "\n")), "\n"))
}

// inset is a row of the frame one cell in from the pane's edge (§4, §7);
// it was drawn at innerWidth.
func (m *Model) inset(row string) string { return " " + padCells(row, m.innerWidth()) + " " }

// innerWidth is the width the frame's own rows draw at: the pane less a
// cell on each side.
func (m *Model) innerWidth() int { return max(1, m.width-2) }

// entryRows is what the newest message needs to show its header, the first
// line of its text and its acknowledgment mark; a longer text wraps past it.
const entryRows = 3

// frameLayout is how many rows each part gets. The audience divider, one
// composer row and the footer come first, then transcript rows for one
// message, which outrank every decoration, then the title band, the conversation bar, the
// rule under it, the box's bottom edge, more composer rows and the picker;
// the transcript takes the rest.
type frameLayout struct {
	header, divider, composerRule bool // composerRule: the line above the to line (§7)
	bar                           int  // conversation bar rows, at most barMaxRows
	agentStatus                   bool // the open conversation's agent status row
	notice                        int  // the chat's own notice under the messages (§5), at most noticeMax rows
	noticeOver                    int  // the notice's rows when it sits over the messages' last rows instead
	transcript                    int
	picker, composer              int
}

func (m *Model) layout() frameLayout {
	l := frameLayout{composer: 1}
	rest := m.height - 3                        // audience divider + one composer row + footer
	l.transcript = max(0, min(entryRows, rest)) // the newest message before any decoration
	rest -= l.transcript
	rest = m.layoutTop(&l, rest)
	rest = m.layoutBottom(&l, rest)
	l.transcript += max(0, rest)
	m.layoutNotice(&l)
	return l
}

// withNotice puts the notice's rows at the bottom of the main area: over
// blank rows, so nothing moves when it comes or goes, else pushing the
// area up, so nothing it shows is hidden.
// The rows are the ones a selection reads too, so a copy takes what is shown.
func withNotice(main []renderLine, notice []string) []renderLine {
	n := len(notice)
	if n == 0 || len(main) < n {
		return main
	}
	rows := plainRows(notice)
	for _, row := range main[len(main)-n:] {
		if strings.TrimSpace(ansi.Strip(row.text)) != "" {
			return append(slices.Clip(main[n:]), rows...)
		}
	}
	return append(slices.Clip(main[:len(main)-n]), rows...)
}

// layoutNotice places the chat's notice (§5). With room to spare it sits
// over the blank row under the messages, so nothing on screen moves when it
// comes or goes; short of rows it takes its own, from the messages.
func (m *Model) layoutNotice(l *frameLayout) {
	text := m.noticeText()
	if text == "" {
		return
	}
	n := min(noticeMax, len(m.noticeLines(text)))
	if l.transcript >= roomyTranscript && m.atNewest() {
		l.noticeOver, n = 1, n-1 // its first row over the blank one under the messages; the rest take rows
	}
	l.notice = min(n, max(0, l.transcript-entryRows))
	l.transcript -= l.notice
	if l.notice > 0 && l.composerRule && l.transcript < roomyTranscript/2 {
		l.composerRule, l.transcript = false, l.transcript+1 // short of rows, the notice sets the composer apart
	}
}

// atNewest: the open conversation shows its newest messages, no panel over
// them, so the row under them is the blank one a notice can sit on and
// what reads as shown is what is drawn.
func (m *Model) atNewest() bool {
	key := m.conv.selected
	switch {
	case m.panel != nil, m.consent != nil:
		return false
	case key.isContact():
		t := m.contacts.threads[key.contact]
		return t == nil || t.offset == 0
	case key.isSpace():
		return m.spaceTabs.offset == 0
	}
	return m.view.following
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
	if rest > 0 {
		l.composerRule, rest = true, rest-1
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
		names = append(names, safe(a.agent)+" · "+safe(a.barLabel(owners))) // a member elsewhere (§4)
	}
	return append(append(names, m.peopleNames(r)...), "you")
}

// footer is the colour band under the input. Its parts come in priority
// order while they fit: a status (a command's result or a refusal), the ack
// reminder with its bound warning, the connection facts, then the key
// reminder on the right unless a status replaced it.
func (m *Model) footer() string {
	w := m.innerWidth()
	actions, facts := m.footerSections()
	files := m.fileButton()
	for drop := 0; ; drop++ {
		left, filesAt, used := footerLeft(actions, facts, files, drop, w)
		right := footerKeys(drop)
		if used+2+ansi.StringWidth(right) <= w || drop == 3 {
			m.filesAt = [2]int{}
			if filesAt[1] > 0 {
				m.filesAt = [2]int{filesAt[0] + 1, filesAt[1] + 1} // the footer sits a cell in
			}
			gap := max(2, w-used-ansi.StringWidth(right))
			return ansi.Truncate(left+strings.Repeat(" ", gap)+right, w, "")
		}
	}
}

// footerHints are the keys at the footer's right, dropped from the left
// as room runs out; F1 help always stays (§7).
var footerHints = []string{"Enter send", "/ commands", "F1 help"}

// footerKeys are the hints left after drop steps: the first step drops
// the agents count, the next the hints one at a time.
func footerKeys(drop int) string {
	return bandMuted.Render(strings.Join(footerHints[max(0, min(drop-1, 2)):], " · "))
}

// footerLeft is the left side after drop steps: what asks for something,
// the files notice, then the agents count unless it was dropped. When
// even that is too wide, it is cut to leave F1 help its room. It returns
// where the files notice sits, for a click, and the cells it uses.
func footerLeft(actions []string, facts, files string, drop, width int) (string, [2]int, int) {
	parts := slices.Clone(actions)
	if files != "" {
		parts = append(parts, files)
	}
	if drop == 0 && facts != "" {
		parts = append(parts, facts)
	}
	room := width
	if drop == 3 {
		room = width - ansi.StringWidth(footerKeys(3)) - 2
	}
	left, used, at := "", 0, [2]int{}
	for _, part := range parts {
		joiner := " · "
		if rest, ok := strings.CutPrefix(part, sectionBreak); ok {
			part, joiner = rest, "  │  " // set apart by a rule, not a dot (#673)
		}
		if left == "" {
			joiner = ""
		}
		start := used + ansi.StringWidth(joiner)
		if part == files {
			at = [2]int{start, start + ansi.StringWidth(part)}
		}
		left, used = left+bandMuted.Render(joiner)+part, start+ansi.StringWidth(part)
	}
	if used > room && files != "" {
		return footerShortFiles(left, at, room)
	}
	if used > room {
		left, used = ansi.Truncate(left, max(0, room), "…"), max(0, room)
	}
	return left, at, used
}

// footerShortFiles keeps "F2 Files" whole at the end, the parts before it
// cut to what is left: the shortcut is the way to the files.
func footerShortFiles(left string, at [2]int, room int) (string, [2]int, int) {
	short := needStyle.Render("F2 Files")
	before := ansi.Truncate(left, at[0], "")
	keep := max(0, room-ansi.StringWidth(short))
	if ansi.StringWidth(before) > keep {
		before = ansi.Truncate(before, max(0, keep-1), "…") + " "
	}
	start := ansi.StringWidth(before)
	return before + short, [2]int{start, start + ansi.StringWidth(short)}, start + ansi.StringWidth(short)
}

// footerSections are the footer's left side (§7): what asks for something
// (a problem, then the reminders) and how many agents are online. With
// /agents open, its counts and the connection instead (#673).
func (m *Model) footerSections() ([]string, string) {
	if m.panel != nil && m.panel.kind == panelAgents {
		return m.agentsFooter(), ""
	}
	var parts []string
	if problem := m.problem(); problem != "" {
		parts = append(parts, bandCut.Render(problem))
	}
	parts = append(parts, m.reminders()...)
	return parts, bandMuted.Render(m.facts())
}

// problem is what keeps the chat from working as it should, or "".
func (m *Model) problem() string {
	switch {
	case m.conn != Connected:
		return m.conn + "…"
	case !m.baseline:
		return "syncing…"
	case m.timeline.paused:
		return "capacity reached: receiving paused"
	}
	return ""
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

// sectionBreak starts a footer part that a rule, not a dot, sets apart.
const sectionBreak = "\x00"

// facts is how many agents are online (§7); under /agents, its own facts.
func (m *Model) facts() string {
	if m.panel != nil && m.panel.kind == panelAgents { // its counts precede the facts (#673)
		conn := m.conn
		if m.conn == Connected && !m.baseline {
			conn = "syncing"
		}
		return m.agentsFacts(conn)
	}
	return plural(len(m.agents.list), "agent") + " online"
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

// mainArea is the transcript, or an open panel in its place, with the
// notice over its last rows when the layout puts it there.
func (m *Model) mainArea(l frameLayout) []renderLine {
	return withNotice(m.mainRows(l), m.noticeRows(l.noticeOver))
}

// mainRows are the transcript's or the panel's rows, l.transcript of them.
func (m *Model) mainRows(l frameLayout) []renderLine {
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
// terminal that is fewer than it sized itself to.
func (m *Model) composerRows(l frameLayout) []string {
	m.compose.setWidth(m.editorWidth())
	return m.inputRows(l.composer)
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

// editorWidth is the width the editor renders at: the pane, a cell in on
// each side (§7).
func (m *Model) editorWidth() int {
	return max(10, m.innerWidth())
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

// hintText is the to line as plain text: who the draft goes to, or why it
// can't be sent.
func (m *Model) hintText() string {
	return plainSegments(m.hintSegments())
}

// audienceSegments is the to line for a resolved audience (§7): "to", whom
// in ink (a room bold, everyone gold), then the facts muted.
func (m *Model) audienceSegments(a audience) []hintSegment {
	segs := []hintSegment{{"to ", mutedStyle}} // only who gets it stands out (§7)
	switch {
	case a.source == SourceReply && a.room != "":
		segs = append(segs, hintSegment{"#" + safe(a.room), titleStyle})
	case a.source == SourceReply:
		segs = append(segs, hintSegment{safe(m.compose.reply.sender), lipgloss.NewStyle()})
	case a.room != "":
		segs = append(segs, hintSegment{"#" + safe(a.room), titleStyle},
			hintSegment{" · " + memberCount(m.roomInfo(a.room)) + m.addressedIn(roomKey(a.room), a.mentions), mutedStyle})
	case a.everyone:
		segs = append(segs, hintSegment{"everyone", everyoneStyle},
			hintSegment{" · " + plural(len(m.agents.list), "agent") + " online" + m.partialNote(), mutedStyle})
	default:
		ids := make([]string, len(a.ids))
		for i, id := range a.ids {
			ids[i] = safe(id)
		}
		segs = append(segs, hintSegment{strings.Join(ids, ", "), lipgloss.NewStyle()}, hintSegment{addressedNote(a.mentions), mutedStyle})
	}
	if a.source == SourceReply {
		segs = append(segs, hintSegment{" · replying to " + m.replyingTo(a) + " · Esc cancels", mutedStyle})
	}
	return segs
}

// replyingTo is the message a reply answers: "#7", with its sender when
// that isn't who the line already names ("claude-1 #7").
func (m *Model) replyingTo(a audience) string {
	r := m.compose.reply
	if a.room == "" {
		return fmt.Sprintf("#%d", r.seq)
	}
	return safe(r.sender) + fmt.Sprintf(" #%d", r.seq)
}

// audienceNotes are the notes after the audience: a name that is also
// another machine's agent, who wasn't seen, a paste's ignored mentions.
func (m *Model) audienceNotes(a audience) string {
	text := m.collisionNote(a.mentions)
	if len(a.notSeen) > 0 {
		text += " (not seen: " + safe(strings.Join(a.notSeen, ", ")) + ")"
	}
	if m.compose.pasted {
		text += " · pasted text, mentions ignored"
	}
	return text
}

func (m *Model) partialNote() string {
	if m.agents.partial {
		return ", partial list"
	}
	return ""
}

// audienceDivider is the to line above the text (§7): who the draft goes
// to, or why it can't go, cut to the width.
func (m *Model) audienceDivider() string {
	return renderSegments(m.hintSegments(), m.innerWidth())
}

// topPanel: the open panel is a screen that starts under the bar, as /pair
// and /agents do (#673), not one rising from the composer.
func (m *Model) topPanel() bool {
	return m.panel != nil && (m.panel.kind == panelPairing || m.panel.kind == panelAgents)
}

// notice is the chat's own word on what just happened (a command's result,
// a refusal, a send's progress), shown as one muted row under the messages
// with the time it came (§5), never in the footer.
type notice struct {
	text string
	at   time.Time
}

// noticeText is what the notice row says now, or "".
func (m *Model) noticeText() string {
	parts := []string{}
	if in := m.send.intent; in != nil && in.State != IntentAccepted {
		parts = append(parts, intentLine(in))
	}
	if m.status != "" {
		parts = append(parts, safe(m.status))
	}
	return strings.Join(parts, " · ")
}

// noticeMax is the most rows a notice takes; a longer one is cut.
const noticeMax = 3

// noticeRows are the notice with its time, muted, wrapped to at most n
// rows, the last cut with "…" when it runs over.
func (m *Model) noticeRows(n int) []string {
	if n <= 0 {
		return []string{}
	}
	lines := m.noticeLines(m.noticeText())
	if len(lines) > n {
		lines = lines[:n]
		lines[n-1] = ansi.Truncate(lines[n-1]+" …", max(1, m.transcriptWidth()-len(body)), "…")
	}
	rows := make([]string, len(lines))
	for i, line := range lines {
		rows[i] = string(body) + mutedStyle.Render(line)
	}
	return rows
}

// noticeRow is the notice's rows as one string, for a test or a check.
func (m *Model) noticeRow() string {
	return strings.Join(m.noticeRows(noticeMax), "\n")
}

// noticeLines is text after its time, wrapped to the pane. The time is when
// this text first showed.
func (m *Model) noticeLines(text string) []string {
	if text != m.notice.text {
		m.notice = notice{text: text, at: time.Now()}
	}
	return wrap(m.notice.at.Format("15:04")+"  "+text, max(1, m.transcriptWidth()-len(body)))
}
