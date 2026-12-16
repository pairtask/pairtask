package chat

import (
	"fmt"
	"slices"
	"strings"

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

// selectedName marks the selected line's machine.
var selectedName = lipgloss.NewStyle().Bold(true).Underline(true)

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

// syncState is a confirmed machine's state from its rounds.
func syncState(s protocol.ContactSyncView) machineState {
	switch {
	case s.Live:
		return machineState{"●", doneStyle, wordConnected}
	case s.LastFailure != "" || s.Failures > 0:
		return machineState{"◐", warnStyle, wordSyncCut}
	case s.LastSuccess != nil:
		return machineState{"●", doneStyle, wordIdle}
	}
	return machineState{"○", mutedStyle, wordNotSeen}
}

// machineName is the one name a paired machine has here; its short key
// when it has none.
func machineName(c protocol.PairingContactView) string {
	if unnamed(c) {
		return protocol.ShortKey(c.IdentityKey)[:4]
	}
	return navMachineName(c)
}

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
	for _, c := range s.Contacts {
		items = append(items, contactAttention(c)...)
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
func contactAttention(c protocol.PairingContactView) []attention {
	st := stateOf(c)
	var out []attention
	switch st.word {
	case wordSyncCut:
		out = append(out, attention{c.IdentityKey, st, syncCutWhat(c.Summary.Sync),
			"Its messages may come late, and rooms it hosts may not list here.", "/pair check " + safe(machineName(c)), ""})
	case wordNotSeen:
		out = append(out, attention{c.IdentityKey, st, notSeenWhat(c), "Its owner opens Pairtask on that machine to bring it back.", "", ""})
	}
	if len(c.SharedBefore) > 0 && !unpairedHere(c) {
		out = append(out, attention{c.IdentityKey, st, remadeWhat(c), "Share them again if you still want it to reach them.", "s share both again", "s"})
	}
	for _, note := range contactNotes(c) {
		out = append(out, attention{c.IdentityKey, st, note, "", "", ""})
	}
	return out
}

// syncCutWhat says since when rounds fail, why, and how many in a row.
func syncCutWhat(s protocol.ContactSyncView) string {
	what := wordSyncCut
	if s.FailingSince != nil {
		what += " since " + when(*s.FailingSince)
	}
	if s.LastFailure != "" {
		what += ": " + safe(s.LastFailure)
	}
	if s.Failures > 1 {
		what += fmt.Sprintf(" (%d in a row)", s.Failures)
	}
	return what
}

// notSeenWhat is "not seen since …", and that it has no name if so.
func notSeenWhat(c protocol.PairingContactView) string {
	what := "not seen since " + pairedSince(c)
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
	return what + ": " + andList(c.SharedBefore) + " " + isAre(len(c.SharedBefore)) + " no longer shared"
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

// isAre is the verb for n names.
func isAre(n int) string {
	if n == 1 {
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
	rows = append(rows, "", m.inviteHistoryRow(), m.selfShortRow())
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
	return rightAligned(left, mutedStyle.Render("Esc closes · ⏎ details (keys, addresses)"), m.transcriptWidth())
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
	rows := []string{"", warnStyle.Render(fmt.Sprintf("NEEDS ATTENTION (%d)", len(items)))}
	for i, it := range items {
		rows = append(rows, m.attentionRow(m.isSelected(i), it)...)
	}
	return rows
}

// isSelected: the screen's i-th selectable line is the selected one.
func (m *Model) isSelected(i int) bool { return m.panel != nil && m.panel.selected == i }

// attentionRow is one item: glyph, name and what, then what it means and
// the action at the right.
func (m *Model) attentionRow(selected bool, it attention) []string {
	name := ""
	if c, ok := m.contact(it.contact); ok {
		name = safe(machineName(c))
	}
	if selected {
		name = selectedName.Render(name)
	}
	rows := []string{it.state.style.Render(it.state.glyph) + " " + padCell(name, 21) + " " + it.what}
	if it.means != "" || it.action != "" {
		rows = append(rows, rightAligned(mutedStyle.Render("  "+it.means), it.action, m.transcriptWidth()))
	}
	if m.panel != nil && m.panel.confirm == it.contact && it.key == "s" {
		rows = append(rows, m.shareConfirmRow(it.contact))
	}
	return rows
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
	rows := []string{"", titleStyle.Render(fmt.Sprintf("ALL (%d)", s.ContactsTotal)) +
		mutedStyle.Render(strings.Repeat(" ", max(1, 24-len(fmt.Sprintf("ALL (%d)", s.ContactsTotal))))+tableHead)}
	spaced := false
	first := len(m.attentionItems())
	for i, c := range s.Contacts {
		rows = append(rows, m.machineRow(c, m.isSelected(first+i)))
		if m.panel != nil && m.panel.open == c.IdentityKey {
			rows = append(rows, machineDetails(c)...)
		}
		spaced = spaced || c.SpaceManaged
	}
	if s.ContactsTruncated {
		rows = append(rows, fmt.Sprintf("(%d more not shown)", s.ContactsTotal-len(s.Contacts)))
	}
	if spaced {
		rows = append(rows, "", mutedStyle.Render("\"via\" a space: the pairing lasts while that space includes both machines."),
			mutedStyle.Render("/pair invite --repair NAME here and /pair redeem --repair there make it direct."))
	}
	return rows
}

// The table's columns: machine, owner, link, state, agents you see.
const tableHead = "owner     link                 state       agents you see"

// machineRow is one machine in the table.
func (m *Model) machineRow(c protocol.PairingContactView, selected bool) string {
	st := stateOf(c)
	name := padCell(safe(machineName(c)), 22)
	if selected {
		name = selectedName.Render(name)
	}
	return st.style.Render(st.glyph) + " " + name + padCell(m.ownerOf(c), 10) +
		padCell(machineLink(c), 21) + st.style.Render(padCell(st.word, 12)) + m.agentsSeen(c)
}

// padCell is s cut or padded to width cells, styles kept.
func padCell(s string, width int) string {
	s = ansi.Truncate(s, width-1, "…")
	return s + strings.Repeat(" ", max(1, width-ansi.StringWidth(s)))
}

// ownerOf is who the machine belongs to, as a space's roster says: "you"
// for this side's own person, "—" when no roster names it.
func (m *Model) ownerOf(c protocol.PairingContactView) string {
	owners := m.rosterOwners()
	owner := owners[c.IdentityKey]
	switch {
	case owner == "":
		return "—"
	case owner == owners[m.selfIdentity()]:
		return "you"
	}
	return safe(owner)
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

// agentsSeen are the agents that machine shares with this one, as its tab
// last read, and how many of this side's agents it no longer gets after a
// re-pair; "—" before its tab has read anything.
func (m *Model) agentsSeen(c protocol.PairingContactView) string {
	t := m.contacts.threads[c.IdentityKey]
	notShared := ""
	if n := len(c.SharedBefore); n > 0 {
		notShared = fmt.Sprintf("%d not shared", n)
	}
	if t == nil || !t.dirKnown || len(t.directory) == 0 {
		if notShared != "" {
			return notShared
		}
		return "—"
	}
	seen := agentNames(t.directory, "")
	if notShared != "" {
		seen += mutedStyle.Render(" · " + notShared)
	}
	return seen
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
	invite := titleStyle.Render("Invite") + "  none open · /pair open"
	if s != nil && s.Invitation != nil {
		invite = titleStyle.Render("Invite") + "  " + s.Invitation.Summary() + " · expires " + when(s.Invitation.ExpiresAt)
		if m.panel != nil && m.panel.code != "" {
			invite += "  code " + titleStyle.Render(safe(m.panel.code)) + "  one-time; never send it in chat"
		}
	}
	n := 0
	if s != nil {
		n = len(m.waitRows(settled))
	}
	verb := "shows"
	if m.panel != nil && m.panel.history {
		verb = "hides"
	}
	return rightAligned(invite, titleStyle.Render("History")+fmt.Sprintf("  %d entries · h %s", n, verb), m.transcriptWidth())
}

// selfShortRow is this machine: its name and its key, short.
func (m *Model) selfShortRow() string {
	s := m.pairing.snapshot
	if s == nil || s.IdentityError != "" {
		return m.selfRow()
	}
	key := s.SelfIdentity
	if k, ok := strings.CutPrefix(key, "sha256:"); ok && len(k) > 16 {
		key = k[:8] + "…" + k[len(k)-8:]
	}
	name := shownName(s.SelfName)
	if name == "" {
		name = "unnamed (" + nameHint + ")"
	}
	row := titleStyle.Render("This machine") + "  " + safe(name)
	if key != "" {
		row += mutedStyle.Render(" · " + key)
	}
	return row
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
	if p.confirm != "" {
		return m.shareConfirmKey(msg), true
	}
	entries := m.pairEntries()
	switch {
	case msg.String() == "up":
		p.selected = max(0, p.selected-1)
	case msg.String() == "down":
		p.selected = min(max(0, len(entries)-1), p.selected+1)
	case msg.String() == "enter":
		p.open = toggled(p.open, selectedEntry(entries, p.selected).contact)
	case msg.Text == "h":
		p.history = !p.history
	case msg.Text == "s":
		p.confirm = sharesAgain(selectedEntry(entries, p.selected))
	default:
		return nil, false
	}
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

func toggled(open, key string) string {
	if open == key {
		return ""
	}
	return key
}

// shareConfirmRow asks before sharing: sharing widens what the other
// machine may reach, so it never happens on one key.
func (m *Model) shareConfirmRow(contact string) string {
	c, _ := m.contact(contact)
	return "  " + titleStyle.Render("Share "+agentNames(c.SharedBefore, "")+" with "+safe(machineName(c))+"?") +
		mutedStyle.Render("  y share · n cancel")
}

// shareConfirmKey is y, which shares the agents shared before the
// re-pair again, or any other key, which cancels.
func (m *Model) shareConfirmKey(msg tea.KeyPressMsg) tea.Cmd {
	p := m.panel
	contact := p.confirm
	p.confirm = ""
	c, ok := m.contact(contact)
	if msg.Text != "y" || !ok {
		m.status = "not shared"
		return nil
	}
	msgOut := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: pairShare, ContactKey: c.IdentityKey,
		MessageID: uuid.NewString(), ContactAgents: slices.Clone(c.SharedBefore)}
	m.status = "sharing " + agentNames(c.SharedBefore, "") + " with " + safe(machineName(c)) + "…"
	return m.request(kindContactShare, msgOut, c.IdentityKey, pairShare, msgOut.MessageID)
}
