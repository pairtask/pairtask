package chat

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/protocol"
)

// /pair as one screen (#673): what needs attention first, each with its
// one action, then every paired machine in one table, then the notes said
// once. Keys, addresses and dates move behind ⏎ on the selected machine.
// One name per machine, the one this side shows everywhere.

// machineState is a paired machine's state in a word, with its glyph and
// colour, so colour is never the only signal.
type machineState struct {
	glyph string
	style lipgloss.Style
	word  string
}

// The words a machine's state takes.
const (
	wordConnected = "connected"
	wordIdle      = "idle"
	wordSyncCut   = "sync cut"
	wordNotSeen   = "not seen"
	wordUnpaired  = "unpaired"
	wordPending   = "pending"
	wordUnknown   = "unknown"
)

// The /pair and /agents screens use the chat's shared styles where they
// draw (#673): needStyle and queueStyle for what needs attention,
// mutedStyle for not seen and for explanations, codeStyle for a command to
// type, and pickStyle, the sidebar's open row, for the cursor. A
// package-level copy of one would keep the colours from before applyTheme.

// stateOf is how a paired machine stands: rounds failing is "sync cut",
// never having synced is "not seen".
func stateOf(c protocol.PairingContactView) machineState {
	switch {
	case unpairedHere(c):
		return machineState{"○", mutedStyle, wordUnpaired}
	case c.Summary == nil:
		return machineState{"○", mutedStyle, wordUnknown}
	case !c.Confirmed:
		return machineState{"●", queueStyle, wordPending}
	}
	return syncState(c.Summary.Sync)
}

// whatStyle is how an item's first line reads: yellow when rounds fail.
func (s machineState) whatStyle() lipgloss.Style {
	if s.word == wordSyncCut {
		return queueStyle
	}
	return lipgloss.NewStyle()
}

// syncState is a confirmed machine's state from its rounds.
func syncState(s protocol.ContactSyncView) machineState {
	switch {
	case s.Live:
		return machineState{"●", doneStyle, wordConnected}
	case s.LastFailure != "" || s.Failures > 0:
		return machineState{"◐", queueStyle, wordSyncCut}
	case s.LastSuccess != nil:
		return machineState{"●", doneStyle, wordIdle}
	}
	return machineState{"○", mutedStyle, wordNotSeen}
}

// machineName is the one name a paired machine has here; the first four
// characters of its key when it has none, the same everywhere (#673).
func machineName(c protocol.PairingContactView) string { return navMachineName(c) }

// unnamed: the machine has no name of its own or from this side.
func unnamed(c protocol.PairingContactView) bool {
	return c.LocalName == "" && ownName(c) == ""
}

// attention is one item that needs the operator: its machine and state,
// what is wrong, a line on what it means, and the one action, with the
// key the panel answers itself.
type attention struct {
	contact string
	state   machineState
	what    string
	means   string
	action  string
	key     string
}

// attentionItems are the paired machines' problems: sync cut first, then
// agents no longer shared after a re-pair, then the rest.
func (m *Model) attentionItems() []attention {
	s := m.pairing.snapshot
	if s == nil {
		return nil
	}
	var items []attention
	unique := func(word string) bool { return m.machineNamed(word) != "" }
	for _, c := range s.Contacts {
		items = append(items, contactAttention(c, unique)...)
	}
	slices.SortStableFunc(items, func(a, b attention) int { return attentionRank(a) - attentionRank(b) })
	return items
}

func attentionRank(a attention) int {
	switch a.state.word {
	case wordSyncCut:
		return 0
	case wordNotSeen:
		return 2
	}
	return 1
}

// contactAttention are one machine's items, if any.
func contactAttention(c protocol.PairingContactView, unique func(string) bool) []attention {
	st := stateOf(c)
	var out []attention
	switch st.word {
	case wordSyncCut:
		out = append(out, attention{c.IdentityKey, st, syncCutWhat(c.Summary.Sync),
			"Its messages may come late, and rooms it hosts may not list here.", checkAction(c, unique), ""})
	case wordNotSeen:
		out = append(out, attention{c.IdentityKey, st, notSeenWhat(c), "Its owner opens Pairtask on that machine to bring it back.", "", ""})
	}
	if len(c.SharedBefore) > 0 && !unpairedHere(c) {
		lost := lostAgents(c.SharedBefore)
		out = append(out, attention{c.IdentityKey, st, remadeWhat(c), "Share " + lost.themIt() + " again if you still want it to reach " + lost.themIt() + ".",
			"s share " + lost.howMany() + " again", "s"})
	}
	for _, note := range contactNotes(c) {
		out = append(out, attention{c.IdentityKey, st, note, "", "", ""})
	}
	return out
}

// checkAction is /pair check NAME when the machine's name is one word
// that names it alone, else the check in its ⇄ tab.
func checkAction(c protocol.PairingContactView, unique func(string) bool) string {
	name := machineName(c)
	if strings.ContainsFunc(name, unicode.IsSpace) || !unique(name) {
		return "/pair check in its ⇄ tab"
	}
	return "/pair check " + safe(name)
}

// syncCutWhat says since when rounds fail, why, and how many in a row.
func syncCutWhat(s protocol.ContactSyncView) string {
	what := wordSyncCut
	if s.FailingSince != nil {
		what += " since " + when(*s.FailingSince)
	}
	what += retryTime(s)
	if s.LastFailure != "" {
		what += ": " + safe(s.FailureWords())
	}
	if s.Failures > 1 {
		what += fmt.Sprintf(" (%d in a row)", s.Failures)
	}
	return what
}

// notSeenWhat is "not seen since …", and that it has no name if so.
func notSeenWhat(c protocol.PairingContactView) string {
	what := "not seen since pairing " + when(c.EstablishedAt)
	if c.MadeAt != nil {
		what = "not seen since re-pairing " + when(*c.MadeAt)
	}
	if unnamed(c) {
		what += " · no name set there"
	}
	return what
}

// remadeWhat says which agents a re-pair stopped sharing.
func remadeWhat(c protocol.PairingContactView) string {
	what := "re-paired"
	if c.MadeAt != nil {
		what += " " + when(*c.MadeAt)
	}
	return what + ": " + andList(c.SharedBefore) + " " + lostAgents(c.SharedBefore).isAre() + " no longer shared"
}

// andList is "a", "a and b", "a, b and c", escaped.
func andList(names []string) string {
	safeNames := make([]string, len(names))
	for i, n := range names {
		safeNames[i] = safe(n)
	}
	if len(safeNames) < 2 {
		return strings.Join(safeNames, "")
	}
	return strings.Join(safeNames[:len(safeNames)-1], ", ") + " and " + safeNames[len(safeNames)-1]
}

// lostAgents are agents a sentence speaks of, for its pronoun and verb.
type lostAgents []string

// themIt is the pronoun for them.
func (agents lostAgents) themIt() string {
	if len(agents) == 1 {
		return "it"
	}
	return "them"
}

// howMany is "it", "both" or "all N" agents.
func (agents lostAgents) howMany() string {
	switch len(agents) {
	case 1:
		return "it"
	case 2:
		return "both"
	}
	return fmt.Sprintf("all %d", len(agents))
}

// isAre is the verb for them.
func (agents lostAgents) isAre() string {
	if len(agents) == 1 {
		return "is"
	}
	return "are"
}

// contactNotes are a machine's other standing notes: paused, held by a
// space, unpaired, a pending notice, a signing problem.
func contactNotes(c protocol.PairingContactView) []string {
	var notes []string
	if pausedHere(c) {
		notes = append(notes, pausedNote)
	}
	if spaceHeld(c) {
		notes = append(notes, spaceHeldNote)
	}
	if unpairedHere(c) {
		notes = append(notes, unpairedNote(c))
	}
	if s := standingLine(c); s != "" {
		notes = append(notes, s)
	}
	if s := signingStatusLabel(c); s != "" {
		notes = append(notes, s)
	}
	return notes
}

// pairPanelRows are the /pair screen.
func (m *Model) pairPanelRows() []string {
	rows := []string{m.pairPanelHeader()}
	rows = append(rows, m.refreshRows()...)
	rows = append(rows, m.attentionRows()...)
	rows = append(rows, m.waitingForYou()...)
	rows = append(rows, m.machineTable()...)
	rows = append(rows, m.waitingForThem()...)
	rows = append(rows, "", m.inviteHistoryRow())
	rows = append(rows, m.selfShortRows()...)
	if m.panel != nil && m.panel.history {
		rows = append(rows, m.settledRows()...)
	}
	return append(rows, "", mutedStyle.Render("Pairing uses CPace, which is experimental and unaudited."))
}

// pairPanelHeader is the title, the count, and the keys on the right.
func (m *Model) pairPanelHeader() string {
	n := 0
	if s := m.pairing.snapshot; s != nil {
		n = s.ContactsTotal
	}
	left := titleStyle.Render("Paired machines") + mutedStyle.Render(fmt.Sprintf("   %d · problems first", n))
	return rightAligned(left, mutedStyle.Render("Esc closes · ⏎ details (keys, addresses)"), m.pairWidth())
}

// rightAligned is left, then right at the line's end when both fit.
func rightAligned(left, right string, width int) string {
	gap := width - ansi.StringWidth(left) - ansi.StringWidth(right) - 1
	if right == "" || gap < 2 {
		return left
	}
	return left + strings.Repeat(" ", gap) + right
}

// attentionRows are the items, two lines each; the selected one's name is
// marked, and its confirm row follows when asked.
func (m *Model) attentionRows() []string {
	items := m.attentionItems()
	if len(items) == 0 {
		return nil
	}
	rows := []string{"", needStyle.Render(fmt.Sprintf("NEEDS ATTENTION (%d)", len(items)))}
	for i, it := range items {
		rows = append(rows, m.pickedIf(m.attentionRow(it), i)...)
	}
	return rows
}

// isSelected: the screen's i-th selectable line is the selected one.
func (m *Model) isSelected(i int) bool { return m.panel != nil && m.panel.selected == i }

// attentionRow is one item: glyph, name and what, then what it means and
// the action at the right.
func (m *Model) attentionRow(it attention) []string {
	name := ""
	if c, ok := m.contact(it.contact); ok {
		name = safe(machineName(c))
	}
	first := it.state.style.Render(it.state.glyph) + " " + padCell(titleStyle.Render(name), 21) + " " + it.state.whatStyle().Render(it.what)
	rows := []string{first}
	rows = append(rows, meansAndAction(it, m.pairWidth())...)
	if m.asksAbout(it) {
		rows = append(rows, shareConfirmRow(*m.panelAsk()))
	}
	return rows
}

// asksAbout: the pending confirm is this item's share.
func (m *Model) asksAbout(it attention) bool {
	ask := m.panelAsk()
	if ask == nil || it.key != "s" {
		return false
	}
	return ask.contact == it.contact
}

// meansAndAction is the item's second line, the action at its right; on
// a pane too narrow for both, the action gets a line of its own.
func meansAndAction(it attention, width int) []string {
	means := mutedStyle.Render("  " + it.means)
	switch {
	case it.means == "" && it.action == "":
		return nil
	case it.action == "":
		return []string{means}
	case ansi.StringWidth(means)+ansi.StringWidth(it.action)+3 <= width:
		return []string{rightAligned(means, codeStyle.Render(it.action), width)}
	}
	return []string{means, "    " + codeStyle.Render(it.action)}
}

// machineTable is every paired machine, one row each, then the note on
// space links, said once.
func (m *Model) machineTable() []string {
	s := m.pairing.snapshot
	if s == nil {
		return nil
	}
	if s.ContactsTotal == 0 {
		return []string{"", "no paired machines yet; /pair open makes a code to share"}
	}
	title := fmt.Sprintf("ALL (%d)", s.ContactsTotal)
	head := tableHead
	if !m.anyOwner() {
		head = strings.TrimPrefix(head, "owner     ")
	}
	rows := []string{"", titleStyle.Render(title) + mutedStyle.Render(strings.Repeat(" ", max(1, 24-len(title)))+head)}
	first := len(m.attentionItems())
	for i, c := range s.Contacts {
		rows = append(rows, m.pickedIf([]string{m.machineRow(c)}, first+i)...)
		rows = append(rows, m.openDetails(c)...)
	}
	if s.ContactsTruncated {
		rows = append(rows, fmt.Sprintf("(%d more not shown)", s.ContactsTotal-len(s.Contacts)))
	}
	return append(rows, spaceNote(s.Contacts)...)
}

// openDetails are the machine's details when ⏎ opened them, else none.
func (m *Model) openDetails(c protocol.PairingContactView) []string {
	if m.panel == nil || m.panel.open != c.IdentityKey {
		return nil
	}
	return machineDetails(c)
}

// spaceNote is the note on space links, once, when any machine has one.
func spaceNote(contacts []protocol.PairingContactView) []string {
	if !slices.ContainsFunc(contacts, func(c protocol.PairingContactView) bool { return c.SpaceManaged }) {
		return nil
	}
	return []string{"", mutedStyle.Render("\"via\" a space: the pairing lasts while that space includes both machines."),
		codeStyle.Render("/pair invite --repair NAME") + mutedStyle.Render(" here and ") + codeStyle.Render("/pair redeem --repair") + mutedStyle.Render(" there make it direct.")}
}

// The table's columns: machine, owner, link, state, agents you see.
const tableHead = "owner     link                 state       agents you see"

// machineRow is one machine in the table.
func (m *Model) machineRow(c protocol.PairingContactView) string {
	st := stateOf(c)
	row := st.style.Render(st.glyph) + " " + padCell(titleStyle.Render(safe(machineName(c))), 22)
	if m.anyOwner() {
		row += mutedStyle.Render(padCell(m.ownerOf(c), 10))
	}
	return row + padCell(machineLink(c), 21) + st.style.Render(padCell(st.word, 12)) + m.agentsSeen(c)
}

// pairWidth is the /pair screen's width: the pane's, at most 100 columns,
// so what sits at the right stays near its row (#673).
func (m *Model) pairWidth() int { return min(m.transcriptWidth(), 100) }

// pickedIf is an entry's rows with its first as the cursor shows it when
// entry i is the selected one: the whole row, to the screen's right edge,
// on the selected background, like the nav's.
func (m *Model) pickedIf(rows []string, i int) []string {
	if m.isSelected(i) {
		rows[0] = m.picked(rows[0])
	}
	return rows
}

func (m *Model) picked(row string) string {
	plain := ansi.Truncate(ansi.Strip(row), m.pairWidth(), "…")
	return pickStyle.Render(plain + strings.Repeat(" ", max(0, m.pairWidth()-ansi.StringWidth(plain))))
}

// padCell is s cut or padded to width cells, styles kept.
func padCell(s string, width int) string {
	s = ansi.Truncate(s, width-1, "…")
	return s + strings.Repeat(" ", max(1, width-ansi.StringWidth(s)))
}

// ownerOf is who the machine belongs to, as a space's roster says: "you"
// for this side's own person, "—" when no roster names it.
func (m *Model) ownerOf(c protocol.PairingContactView) string {
	owner, ok := m.rosterPerson(c.IdentityKey)
	switch {
	case m.samePerson(c.IdentityKey), ok && m.ownPerson(owner):
		return "you"
	case !ok:
		return ""
	}
	return safe(owner.Name)
}

// rosterPerson is the person a space's roster lists the machine under.
func (m *Model) rosterPerson(workspace string) (protocol.SpacePerson, bool) {
	for _, p := range m.spaceTabs.people {
		for _, w := range p.Workspaces {
			if w.Workspace == workspace {
				return p, true
			}
		}
	}
	return protocol.SpacePerson{}, false
}

// ownPerson: p is the person this machine is listed under, by person ID,
// never by a display name two people may share.
func (m *Model) ownPerson(p protocol.SpacePerson) bool {
	self, ok := m.rosterPerson(m.selfIdentity())
	return ok && p.Person != "" && p.Person == self.Person
}

// samePerson: the machine signs with a person key this operator accepted
// as their own (#636), as its tab last read.
func (m *Model) samePerson(contact string) bool {
	t := m.contacts.threads[contact]
	if t == nil || t.personKeys == nil {
		return false
	}
	return slices.ContainsFunc(t.personKeys.Keys, func(k protocol.PersonKey) bool { return k.Self && k.Accepted })
}

// anyOwner: some machine in the table has an owner to show; with none,
// the column goes.
func (m *Model) anyOwner() bool {
	s := m.pairing.snapshot
	return s != nil && slices.ContainsFunc(s.Contacts, func(c protocol.PairingContactView) bool { return m.ownerOf(c) != "" })
}

// machineLink is direct, or via the space that made it.
func machineLink(c protocol.PairingContactView) string {
	if !c.SpaceManaged {
		return "direct"
	}
	if c.MadeBySpace != "" {
		return "via " + safe(c.MadeBySpace)
	}
	return "via a space"
}

// agentsSeen are that machine's agents shared with this one, as its tab
// last read; "—" when none or not read yet. This side's agents it lost in
// a re-pair are an attention item, never this column.
func (m *Model) agentsSeen(c protocol.PairingContactView) string {
	if seen := m.seenDirectory(c.IdentityKey); seen != "" {
		return seen
	}
	return mutedStyle.Render("—")
}

// seenDirectory is what the machine shares, as its tab last read; "" when
// nothing or not read yet.
func (m *Model) seenDirectory(contact string) string {
	t := m.contacts.threads[contact]
	if t == nil || !t.dirKnown {
		return ""
	}
	return agentNames(t.directory, "")
}

// machineDetails are what ⏎ shows of a machine: key, who dials, since
// when, how it was made, and its standing in full.
func machineDetails(c protocol.PairingContactView) []string {
	dials := "waits to be dialed"
	if c.Dials {
		dials = "this side dials " + safe(c.Destination)
	}
	rows := []string{mutedStyle.Render(fmt.Sprintf("    %s · %s · %s", safe(c.IdentityKey), dials, pairedSince(c)))}
	if c.LocalName != "" {
		rows = append(rows, mutedStyle.Render("    named here;"+strings.TrimSuffix(strings.TrimPrefix(aliasNote(c), " (renamed by you;"), ")")))
	}
	if c.SpaceManaged {
		rows = append(rows, mutedStyle.Render("    "+spaceLinkNote))
	}
	return append(rows, mutedStyle.Render("    "+standing(c).words))
}

// inviteHistoryRow is the invitation at the left and the history at the
// right, each in a few words.
func (m *Model) inviteHistoryRow() string {
	s := m.pairing.snapshot
	invite := mutedStyle.Render("Invite") + "  none open · " + codeStyle.Render("/pair open")
	if s != nil && s.Invitation != nil {
		invite = mutedStyle.Render("Invite") + "  " + s.Invitation.Summary() + " · expires " + when(s.Invitation.ExpiresAt)
		if m.panel != nil && m.panel.code != "" {
			invite += "  code " + titleStyle.Render(safe(m.panel.code)) + "  one-time; never send it in chat"
		}
	}
	n := 0
	if s != nil {
		n = len(m.waitRows(settled))
	}
	return rightAligned(invite, mutedStyle.Render("History")+"  "+m.historyWords(n), m.pairWidth())
}

// historyWords are how many entries the history holds and the key that
// shows or hides them; "none" without a key when it is empty.
func (m *Model) historyWords(n int) string {
	if n == 0 {
		return "none"
	}
	verb := "shows"
	if m.panel != nil && m.panel.history {
		verb = "hides"
	}
	return fmt.Sprintf("%d entries · ", n) + codeStyle.Render("h "+verb)
}

// selfShortRows are this machine: its name and its key, short; without a
// name, also the command that gives it one, on a line of its own.
func (m *Model) selfShortRows() []string {
	s := m.pairing.snapshot
	if s == nil || s.IdentityError != "" {
		return []string{m.selfRow()}
	}
	key := s.SelfIdentity
	if k, ok := strings.CutPrefix(key, "sha256:"); ok && len(k) > 16 {
		key = k[:8] + "…" + k[len(k)-8:]
	}
	name, named := shownName(s.SelfName), true
	shown := titleStyle.Render(safe(name))
	if name == "" {
		shown, named = "unnamed", false
	}
	row := mutedStyle.Render("This machine") + "  " + shown
	if key != "" {
		row += mutedStyle.Render(" · " + key)
	}
	if named {
		return []string{row}
	}
	return []string{row, mutedStyle.Render("  name it on its host: ") + codeStyle.Render(nameHint)}
}

// pairEntry is one selectable line of the screen: an attention item, or
// a machine in the table.
type pairEntry struct {
	contact string
	item    *attention
}

// pairEntries are the screen's selectable lines, in order: the attention
// items, then every machine in the table.
func (m *Model) pairEntries() []pairEntry {
	var out []pairEntry
	for _, it := range m.attentionItems() {
		out = append(out, pairEntry{contact: it.contact, item: &it})
	}
	if s := m.pairing.snapshot; s != nil {
		for _, c := range s.Contacts {
			out = append(out, pairEntry{contact: c.IdentityKey})
		}
	}
	return out
}

// pairPanelKey handles the /pair screen's own keys: ↑↓ select, ⏎ shows
// or hides the selected machine's details, s asks to share again, h
// shows or hides the history. A confirm row takes y to act; any other key
// cancels it.
func (m *Model) pairPanelKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	p := m.panel
	entries := m.pairEntries()
	switch {
	case msg.String() == "up":
		p.selected = max(0, p.selected-1)
	case msg.String() == "down":
		p.selected = min(max(0, len(entries)-1), p.selected+1)
	case msg.String() == "enter":
		m.openSelected(entries)
	case msg.Text == "h":
		p.history = !p.history
	case msg.Text == "s":
		p.confirm = m.askFor(sharesAgain(selectedEntry(entries, p.selected)))
	default:
		return nil, false
	}
	m.keepFocusVisible()
	return nil, true
}

// selectedEntry is the selected line, or none.
func selectedEntry(entries []pairEntry, i int) pairEntry {
	if i < 0 || i >= len(entries) {
		return pairEntry{}
	}
	return entries[i]
}

// sharesAgain is the machine an entry shares again with, or "".
func sharesAgain(e pairEntry) string {
	if e.item == nil || e.item.key != "s" {
		return ""
	}
	return e.contact
}

// openSelected shows or hides the selected machine's details, which sit
// under its row in the table; from an attention item the selection moves
// to that row, so the details show where the eye is (#673).
func (m *Model) openSelected(entries []pairEntry) {
	p := m.panel
	e := selectedEntry(entries, p.selected)
	p.toggleOpen(e.contact)
	if e.item == nil {
		return
	}
	for i, other := range entries {
		if other.item == nil && other.contact == e.contact {
			p.selected = i
			return
		}
	}
}

// toggleOpen shows the machine's details, or hides them when shown.
func (p *panel) toggleOpen(contact string) {
	if p.open == contact {
		p.open = ""
		return
	}
	p.open = contact
}

// shareAsk is a share the operator was asked to confirm, frozen when
// asked: the machine, its pairing, and exactly the agents shown.
type shareAsk struct {
	contact, name string
	epoch         int64
	agents        []string
}

// askFor freezes the share for contact as it stands now, or nil.
func (m *Model) askFor(contact string) *shareAsk {
	c, ok := m.contact(contact)
	if contact == "" || !ok {
		return nil
	}
	return &shareAsk{contact: contact, name: machineName(c), epoch: c.PairingEpoch, agents: slices.Clone(c.SharedBefore)}
}

// panelAsk is the open /pair screen's pending confirm, or nil.
func (m *Model) panelAsk() *shareAsk {
	if m.panel == nil {
		return nil
	}
	return m.panel.confirm
}

// shareConfirmRow asks before sharing: sharing widens what the other
// machine may reach, so it never happens on one key.
func shareConfirmRow(ask shareAsk) string {
	return "  " + titleStyle.Render("Share "+agentNames(ask.agents, "")+" with "+safe(ask.name)+"?") +
		mutedStyle.Render("  y share · n cancel")
}

// shareConfirmKey is y, which shares exactly the agents asked about, if
// the machine and its pairing are still as they were; any other key,
// paging included, cancels.
func (m *Model) shareConfirmKey(msg tea.KeyPressMsg) tea.Cmd {
	ask := m.panel.confirm
	m.panel.confirm = nil
	if msg.Text != "y" {
		m.status = "not shared"
		return nil
	}
	if !m.askStands(*ask) {
		m.status = "not shared: " + safe(ask.name) + " changed since you were asked; s to see it again"
		return nil
	}
	out := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: pairShare, ContactKey: ask.contact,
		MessageID: uuid.NewString(), ContactAgents: slices.Clone(ask.agents)}
	m.status = "sharing " + agentNames(ask.agents, "") + " with " + safe(ask.name) + "…"
	return m.request(kindContactShare, out, ask.contact, pairShare, out.MessageID)
}

// askStands: the machine is still paired under the same pairing, and its
// agents shared before the re-pair are still exactly those asked about.
func (m *Model) askStands(ask shareAsk) bool {
	c, ok := m.contact(ask.contact)
	if !ok || unpairedHere(c) {
		return false
	}
	return c.PairingEpoch == ask.epoch && slices.Equal(c.SharedBefore, ask.agents)
}

// keepFocusVisible scrolls the screen so the selected line, with its
// confirm row or details, is in view as drawn: rows wrapped at the
// pane's width, as panelRows wraps them.
func (m *Model) keepFocusVisible() {
	p := m.panel
	start, end := m.focusSpan()
	rows := m.pairPanelRows()
	top, bottom := screenRows(rows[:min(start, len(rows))], m.width), screenRows(rows[:min(end, len(rows))], m.width)
	body := max(1, m.layout().transcript-1)
	if bottom > p.offset+body {
		p.offset = bottom - body
	}
	if top < p.offset {
		p.offset = top
	}
}

// screenRows is how many screen rows rows take when drawn at width.
func screenRows(rows []string, width int) int {
	n := 0
	for _, row := range rows {
		n += len(wrap(row, max(minWidth, width)))
	}
	return n
}

// focusSpan is the selected line's block among pairPanelRows' rows: its
// first row and the row after it, its confirm row or details included.
func (m *Model) focusSpan() (int, int) {
	items := m.attentionItems()
	row := 1 + len(m.refreshRows())
	if i := m.panel.selected; i < len(items) {
		start := row + 2 + m.itemRows(items[:i]) // a blank and NEEDS ATTENTION first
		return start, start + len(m.attentionRow(items[i]))
	}
	row += len(m.attentionRows()) + len(m.waitingForYou()) + 2 // a blank and ALL
	j := m.panel.selected - len(items)
	start := row + m.machineRows(j)
	return start, row + m.machineRows(j+1)
}

// itemRows are the rows the items take.
func (m *Model) itemRows(items []attention) int {
	n := 0
	for _, it := range items {
		n += len(m.attentionRow(it))
	}
	return n
}

// machineRows are the rows the table's first n machines take, details
// included.
func (m *Model) machineRows(n int) int {
	s := m.pairing.snapshot
	if s == nil {
		return 0
	}
	rows := 0
	for _, c := range s.Contacts[:min(n, len(s.Contacts))] {
		rows += 1 + len(m.openDetails(c))
	}
	return rows
}

// confirming: the /pair screen waits for y or n.
func (m *Model) confirming() bool { return m.panelAsk() != nil }
