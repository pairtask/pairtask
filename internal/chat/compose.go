package chat

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

// composerMaxLines bounds the composer's height on screen: it grows with the
// draft, soft-wrapped rows included, up to this many rows and scrolls inside
// after that.
const composerMaxLines = 6

// composerMaxContentLines keeps the editor's content guard out of the way: the
// draft is bounded by the payload limit at send time, not by its row count.
const composerMaxContentLines = 1 << 20

// composer is the single input: the draft, its explicit audience and reply,
// the command line and the open picker.
type composer struct {
	editor textarea.Model
	width  int          // the outer width the editor was last sized to
	pasted bool         // the draft began with pasted text: literal, never parsed
	guard  string       // the draft text a command-like send was held on; Enter again sends it
	slash  bool         // the draft began with "//": a literal "/" chosen on purpose, never held
	to     []string     // /to audience
	reply  *replyTarget // frozen reply target
	cmd    *commandLine
	picker *picker
	picked spacePicks
	// private is a ⇄ tab's private draft to their operator alone (#663);
	// legacy, that the shown draft was begun while the broker sent untagged
	// text to their operator alone.
	private privateDraft
	slot    draftSlot // what the shown ⇄ draft was begun under (#663)
}

// replyTarget is frozen from a received entry when /reply runs.
type replyTarget struct {
	messageID string
	sender    string
	seq       uint64
	public    bool   // a reply to a public "*" goes to everyone, or to its room
	room      string // the parent's room; the broker keeps the reply there
}

// commandLine is the separate input for commands; it never touches the draft.
type commandLine struct {
	input     textinput.Model
	pasted    []bool   // per rune: pasted, never typed; a pasted command name never runs
	dismissed *string  // the text an argument picker was closed on with Esc
	files     fileLine // what a /file line read for its choices
}

// Picker kinds.
const (
	PickerAgent   = "agent"
	PickerCommand = "command"
)

type picker struct {
	kind     string
	items    []string
	selected int
	action   string // what a review picker does with its choice
}

func newComposer() composer {
	editor := textarea.New()
	editor.SetStyles(editorStyles())
	editor.ShowLineNumbers = false
	editor.Prompt = "› "
	editor.Placeholder = "Message everyone · @ for one agent"
	editor.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("shift+enter", "alt+enter", "ctrl+j"))
	editor.DynamicHeight, editor.MinHeight, editor.MaxHeight = true, 1, composerMaxLines
	editor.MaxContentHeight = composerMaxContentLines
	editor.Focus()
	return composer{editor: editor}
}

// setWidth sizes the editor to an outer width, once per change: the editor
// reports its inner width, so the outer one is remembered here.
func (c *composer) setWidth(outer int) {
	if c.width == outer {
		return
	}
	c.width = outer
	c.editor.SetWidth(outer)
}

// draftEmpty reports an empty draft (whitespace included).
func (c *composer) draftEmpty() bool {
	return c.editor.Value() == ""
}

// setDraft replaces the text, keeping whether it was pasted: pasted text
// stays literal wherever it moves.
func (c *composer) setDraft(text string, pasted bool) {
	c.editor.SetValue(text)
	c.slot.mixed = nil
	c.editor.CursorEnd()
	c.pasted, c.guard = pasted && text != "", ""
}

// resetDraft clears the draft and the metadata that belongs to it.
func (c *composer) resetDraft() {
	c.editor.Reset()
	c.slot.mixed = nil
	c.pasted, c.to, c.reply, c.picker, c.guard, c.slash, c.picked = false, nil, nil, nil, "", false, nil
}

// editorKey handles a key while the draft has the input.
func (m *Model) editorKey(msg tea.KeyPressMsg) tea.Cmd {
	c := &m.compose
	if c.picker != nil {
		if cmd, handled := m.pickerKey(msg); handled {
			return cmd
		}
	}
	if cmd, handled := m.draftKey(msg); handled {
		return cmd
	}
	if msg.Text == "/" && c.draftEmpty() {
		m.openCommandLine()
		return nil
	}
	m.endRecall() // any edit leaves an ordinary draft
	cmd := m.updateEditor(msg)
	m.afterEdit()
	return cmd
}

// escape undoes the newest thing Esc can: a recall, a search for a
// request, a review lookup, else a bound reply, keeping the text.
func (m *Model) escape() {
	switch {
	case m.recalling != nil:
		m.endRecall()
	case m.stopNav():
	case m.cancelLookup():
		m.status = "review lookup cancelled: nothing sent"
	case m.leavePrivate():
	default:
		m.cancelReply()
	}
}

// draftKey handles the keys the editor never sees: Enter sends, Esc ends a
// recall, or else cancels a bound reply, keeping the text; Tab cycles
// views, and Up/Down walk sent messages while a recall owns the draft.
func (m *Model) draftKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "enter":
		return m.enter(), true
	case "esc":
		m.escape()
		return nil, true
	case "tab", "shift+tab":
		m.switchView(msg.String())
		return nil, true
	case "up":
		return nil, m.recallUp()
	case "down":
		return nil, m.recallDown()
	}
	return nil, false
}

// switchView cycles the conversation bar from the editor: Tab forward,
// Shift+Tab back. A picker owns these keys first.
func (m *Model) switchView(key string) {
	m.refreshDirectory()
	if key == "tab" {
		m.cycleView(1)
		return
	}
	m.cycleView(-1)
}

// enter sends, or turns a trailing backslash into a line break.
func (m *Model) enter() tea.Cmd {
	c := &m.compose
	value := c.editor.Value()
	if strings.HasSuffix(value, `\`) && c.editor.Line() == c.editor.LineCount()-1 {
		c.editor.SetValue(strings.TrimSuffix(value, `\`) + "\n")
		c.trackDraft(value, false)
		m.afterEdit()
		return nil
	}
	if m.conv.selected.isHosted() {
		return m.hostedSubmit(m.conv.selected) // a room on a paired machine (#663)
	}
	if m.conv.selected.isContact() {
		return m.contactSubmit() // a contact tab sends to the workspace
	}
	if m.conv.selected.isSpace() {
		return m.spaceSubmit() // a space tab sends to the machines it tags
	}
	return m.submit()
}

func (m *Model) updateEditor(msg tea.Msg) tea.Cmd {
	c := &m.compose
	_, paste := msg.(tea.PasteMsg)
	before := c.beforeEdit(paste)
	var cmd tea.Cmd
	c.editor, cmd = c.editor.Update(msg)
	c.trackDraft(before, paste)
	return cmd
}

// afterEdit refreshes the draft's derived state: the paste flag resets on an
// empty draft and the mention picker follows the cursor's token. The editor
// sizes itself to its visual rows.
func (m *Model) afterEdit() {
	c := &m.compose
	if c.draftEmpty() {
		c.pasted, c.slash = false, false
	}
	c.guard = "" // any edit arms the send guard again
	m.noteDraft()
	m.dropPicks()
	m.refreshAgentPicker()
}

// paste inserts pasted text as one insertion; it never sends, runs a
// command or picks anything.
func (m *Model) paste(msg tea.PasteMsg) tea.Cmd {
	if m.consent != nil { // never a choice, never the draft underneath
		return nil
	}
	m.typingOverRelease()
	c := &m.compose
	if c.cmd != nil {
		c.picker = nil // a paste completes nothing
		return c.cmd.update(msg, true)
	}
	if c.draftEmpty() {
		c.pasted = true
	}
	c.picker, c.guard = nil, ""
	m.endRecall() // pasting edits the draft
	return m.updateEditor(msg)
}

// refreshAgentPicker opens the @ picker while the cursor is in an unfinished
// mention, and closes it otherwise.
func (m *Model) refreshAgentPicker() {
	c := &m.compose
	edit, ok := c.mentionAtCursor()
	if !ok {
		c.closePicker(PickerAgent)
		return
	}
	items := m.mentionCandidates(edit.fragment)
	if len(items) == 0 || edit.completeName(items) {
		c.picker = nil
		return
	}
	c.picker = &picker{kind: PickerAgent, items: items, selected: c.keptAgent(items)}
}

// keptAgent keeps the highlighted agent highlighted when the choices change
// under it, by its ID, never by its position; a choice that went away
// starts at the top.
func (c *composer) keptAgent(items []string) int {
	p := c.openPicker(PickerAgent)
	if p == nil || p.selected >= len(p.items) {
		return 0
	}
	return max(slices.Index(items, p.items[p.selected]), 0)
}

// openPicker is the open picker of kind, or nil.
func (c *composer) openPicker(kind string) *picker {
	if c.picker != nil && c.picker.kind == kind {
		return c.picker
	}
	return nil
}

func (c *composer) closePicker(kind string) {
	if c.openPicker(kind) != nil {
		c.picker = nil
	}
}

// pickerKey handles keys while a picker is open. Tab and Enter only complete.
func (m *Model) pickerKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	p := m.compose.picker
	switch msg.String() {
	case "up":
		p.selected = (p.selected - 1 + len(p.items)) % len(p.items)
	case "down":
		p.selected = (p.selected + 1) % len(p.items)
	case "enter", "tab":
		m.complete(p.items[p.selected])
	case "esc":
		m.compose.picker = nil
	default:
		return nil, false
	}
	return nil, true
}

// complete replaces the typed "@fragment" with the picked ID. An ID that
// can't be written as a mention becomes the /to audience instead.
func (m *Model) complete(id string) {
	if m.completeMode(id) {
		return
	}
	c := &m.compose
	edit, ok := c.mentionAtCursor()
	if !ok {
		c.picker = nil
		return
	}
	// An agent named "all" must never become the everyone keyword.
	if id == "all" || !writableMention(id) {
		m.pickLiteral(id, edit)
		return
	}
	text := "@" + id
	if edit.after == "" {
		text += " "
	}
	c.replaceMention(edit, text)
	if edit.leading() {
		m.pinPick(parseTag(id))
	}
	m.afterEdit()
	c.closePicker(PickerAgent)
}

// pickLiteral sets a /to audience for an ID that isn't a valid mention.
func (m *Model) pickLiteral(id string, edit mentionEdit) {
	c := &m.compose
	c.picker = nil
	if strings.TrimSpace(edit.before+edit.after) != "" {
		m.status = "remove the other text to address " + safe(id)
		return
	}
	if c.reply != nil {
		m.status = "use /reply cancel first"
		return
	}
	c.replaceMention(edit, "")
	c.to = []string{id}
	m.afterEdit()
}

// openCommandLine starts a command; the draft is kept as it is.
func (m *Model) openCommandLine() {
	input := textinput.New()
	input.SetStyles(commandStyles())
	input.Prompt = "/"
	input.SetWidth(m.compose.width - 2)
	input.Focus()
	m.compose.cmd = &commandLine{input: input}
	m.compose.picker = nil
	m.refreshCommandPicker()
}

// tabCommandLine completes the picked command name or argument.
func (m *Model) tabCommandLine() {
	if m.compose.openPicker(PickerArgument) != nil {
		m.completeArgument()
		return
	}
	m.completeCommand()
}

// escCommandLine closes an argument picker first, then the line.
func (m *Model) escCommandLine() {
	c := &m.compose
	if c.openPicker(PickerArgument) != nil {
		value := c.cmd.input.Value()
		c.picker, c.cmd.dismissed = nil, &value
		return
	}
	m.closeCommandLine()
}

// enterCommandLine completes an argument, completes and runs a picked
// command, or runs the line.
func (m *Model) enterCommandLine() tea.Cmd {
	switch {
	case m.completingArgument():
		m.completeArgument()
		return m.runIfComplete()
	case m.compose.openPicker(PickerCommand) != nil:
		return m.runPicked()
	}
	return m.runCommandLine()
}

func (m *Model) closeCommandLine() {
	m.compose.cmd = nil
	m.compose.picker = nil
}

// commandKey handles a key on the command line, then asks for what a
// /file line's choices still need read.
func (m *Model) commandKey(msg tea.KeyPressMsg) tea.Cmd {
	return tea.Batch(m.commandLineKey(msg), m.fileChoiceReads())
}

func (m *Model) commandLineKey(msg tea.KeyPressMsg) tea.Cmd {
	if cmd, handled := m.commandControl(msg); handled {
		return cmd
	}
	line := m.compose.cmd
	if msg.Text == "/" && line.input.Value() == "" {
		m.slashDraft()
		return nil
	}
	cmd := line.update(msg, false)
	m.refreshCommandPicker()
	return cmd
}

func (m *Model) commandControl(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "esc":
		m.escCommandLine()
	case "enter":
		return m.enterCommandLine(), true
	case "tab":
		m.tabCommandLine()
	case "up", "down":
		if m.compose.picker != nil {
			m.pickerKey(msg)
		}
	default:
		return nil, false
	}
	return nil, true
}

// slashDraft handles "//": it leaves command mode and starts a draft
// beginning with "/".
func (m *Model) slashDraft() {
	c := &m.compose
	m.closeCommandLine()
	if c.draftEmpty() {
		c.editor.SetValue("/")
		c.editor.CursorEnd()
		c.slash = true
	}
}

func (m *Model) refreshCommandPicker() {
	c := &m.compose
	if l, hasArgs := splitArgLine(c.cmd.input.Value()); hasArgs {
		m.refreshArgumentPicker(l)
		return
	}
	items := m.commandCandidates(argument(c.cmd.input.Value()))
	if len(items) == 0 {
		c.picker = nil
		return
	}
	c.picker = &picker{kind: PickerCommand, items: items}
}

// completeCommand inserts the selected command name; it never runs it.
func (m *Model) completeCommand() {
	c := &m.compose
	if c.picker == nil || c.picker.kind != PickerCommand {
		return
	}
	c.cmd.set(c.picker.items[c.picker.selected] + " ")
	c.picker = nil
	m.refreshCommandPicker() // a command's first argument may complete too
}

// runPicked completes the highlighted command and runs it when it runs
// without an argument; a command that needs one stays on the line, completed,
// waiting for it.
func (m *Model) runPicked() tea.Cmd {
	if !m.compose.cmd.trusted() {
		return m.runCommandLine() // refused: a pasted command name never runs
	}
	m.completeCommand()
	name := strings.TrimSpace(m.compose.cmd.input.Value())
	if cmd, handled := m.awaitsWord(); handled {
		return cmd
	}
	if m.offersWord(byName(name), "") {
		return nil
	}
	return m.runCommand(argument(name), "")
}

// key routes a key press: global keys, then the help panel, then the
// command line, then the draft.
func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	msg = m.pagingShortcut(msg)
	if m.consent != nil { // the held-request preview takes every key first (#293)
		return m.consentKey(msg)
	}
	if cmd, handled := m.pendingKey(msg); handled {
		return cmd
	}
	if m.goTo != nil { // Go to takes every key while it is open (§3)
		return m.goToKey(msg)
	}
	if msg.Code == 'g' && msg.Mod == tea.ModCtrl {
		m.openGoTo()
		return nil
	}
	if cmd, handled := m.globalKey(msg); handled {
		return cmd
	}
	if m.compose.cmd != nil {
		return m.commandKey(msg)
	}
	if cmd, handled := m.reviewPickerKey(msg); handled {
		return cmd
	}
	if m.panel != nil {
		return m.panelKey(msg)
	}
	return m.editorKey(msg)
}

// On compact keyboards, Shift+arrows can page without Fn. Keep them
// available for selecting text whenever the editor has a draft to select.
// Translate before routing so a modal preview still owns its own scrolling.
func (m *Model) pagingShortcut(msg tea.KeyPressMsg) tea.KeyPressMsg {
	const locks = tea.ModCapsLock | tea.ModNumLock | tea.ModScrollLock
	if msg.Mod&^locks != tea.ModShift || m.editingDraftText() {
		return msg
	}
	switch msg.Code {
	case tea.KeyUp:
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case tea.KeyDown:
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	}
	return msg
}

func (m *Model) editingDraftText() bool {
	if m.panel != nil || m.consent != nil {
		return false
	}
	return m.compose.cmd == nil && !m.compose.draftEmpty()
}

// globalKeys act in every input mode.
var globalKeys = map[string]func(*Model) tea.Cmd{
	"ctrl+q":   (*Model).quit,
	"ctrl+c":   (*Model).quit,
	"f1":       func(m *Model) tea.Cmd { m.toggleHelp(); return nil },
	"f2":       (*Model).toggleFiles,
	"ctrl+k":   func(m *Model) tea.Cmd { m.ensureCommandLine(); return nil },
	"ctrl+r":   (*Model).ctrlR,
	"pgup":     func(m *Model) tea.Cmd { return m.page(-1) },
	"pgdown":   func(m *Model) tea.Cmd { return m.page(1) },
	"ctrl+end": func(m *Model) tea.Cmd { m.follow(); return nil },
	"ctrl+b":   (*Model).toggleSidebar,
}

func (m *Model) globalKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	key := msg.String()
	if handle := globalKeys[key]; handle != nil {
		return handle(m), true
	}
	if digit, ok := altDigit(key); ok {
		m.altJump(digit)
		return nil, true
	}
	m.optionHint(msg)
	return nil, false
}

// altDigit reads Alt+1..9 as a bar position.
func altDigit(key string) (int, bool) {
	digit, ok := strings.CutPrefix(key, "alt+")
	if !ok || len(digit) != 1 {
		return 0, false
	}
	position := int(digit[0] - '0')
	return position, position >= 0 && position <= 9 // 0 only as a second digit (altJump)
}

// panelKey: Esc closes the panel, and "/" starts a command over it, so a
// panel opened by a command doesn't have to be closed to type the next one.
func (m *Model) panelKey(msg tea.KeyPressMsg) tea.Cmd {
	if cmd, handled := m.screenKey(msg); handled {
		return cmd
	}
	switch {
	case msg.String() == "esc":
		m.panel = nil
	case msg.Text != "" && m.typingOverRelease():
		return m.editorKey(msg)
	case msg.Text == "c" && m.panel.kind == panelSpace:
		return m.spacePanelCopy()
	case msg.Text == "/":
		m.openCommandLine()
	}
	return nil
}

// screenKey gives a key to the /pair or /agents screen when one is open
// and takes it.
func (m *Model) screenKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch m.panel.kind {
	case panelPairing:
		return m.pairPanelKey(msg)
	case panelAgents:
		return nil, m.agentsPanelKey(msg)
	case panelFiles:
		return m.filesPanelKey(msg)
	}
	return nil, false
}

func (m *Model) ensureCommandLine() {
	if m.compose.cmd == nil {
		m.openCommandLine()
	}
}

// page scrolls an open panel, or the transcript.
func (m *Model) page(direction int) tea.Cmd {
	if m.panel != nil {
		m.panel.scroll(direction, m.layout().transcript)
		return nil
	}
	return m.scrollPage(direction)
}

// ctrlR retries a stopped connection, otherwise replies to the newest
// message to the operator.
func (m *Model) ctrlR() tea.Cmd {
	if m.conn == OwnerBusy || m.conn == Stopped {
		return m.manualRetry()
	}
	m.replyCommand("")
	return nil
}

// manualRetry reconnects after owner_busy on reconnect, on request only.
func (m *Model) manualRetry() tea.Cmd {
	m.conn = Reconnecting
	m.status = "retrying"
	return m.dial()
}

func (m *Model) resize(size tea.WindowSizeMsg) {
	m.termWidth, m.height = size.Width, size.Height
	m.width = m.contentWidth()
	m.compose.setWidth(m.editorWidth())
	for _, v := range m.conv.saved {
		v.compose.setWidth(m.editorWidth())
	}
}

// pendingKey is a key something pending takes first: Esc while a held
// request opens, and any key while the /pair screen asks y or n (#673).
func (m *Model) pendingKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if m.consentOpening != "" && msg.String() == "esc" {
		m.cancelConsentOpening()
		return nil, true
	}
	if m.confirming() {
		return m.shareConfirmKey(msg), true
	}
	return nil, false
}
