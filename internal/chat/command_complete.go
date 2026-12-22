package chat

import (
	"maps"
	"slices"
	"strings"
	"unicode"
)

// PickerArgument completes a command's argument: room names and the words
// of /rooms, agent mentions in /rooms add|remove and /chat (#164), the
// words and listed review IDs of /review status|cancel (#208), and /file's
// words, files, agents and paths (#690).
const PickerArgument = "argument"

// argLine is a command line split for completion: the command name, the
// complete words before the cursor, and the word being typed (possibly
// empty after a space). rest is everything after the name as typed, for a
// command whose argument keeps its own spaces.
type argLine struct {
	name    string
	words   []string
	current string
	rest    string
}

func splitArgLine(text string) (argLine, bool) {
	name, rest, hasArgs := strings.Cut(text, " ")
	if !hasArgs {
		return argLine{}, false
	}
	cut := strings.LastIndex(rest, " ") + 1
	return argLine{name: name, words: strings.Fields(rest[:cut]), current: rest[cut:], rest: rest}, true
}

// typed are the agent IDs already on the line, so they aren't offered twice.
func (l argLine) typed() map[string]bool {
	out := map[string]bool{}
	for _, w := range l.words {
		if id, ok := strings.CutPrefix(w, "@"); ok {
			out[id] = true
		}
	}
	return out
}

// argumentCandidates lists the completions for the word being typed.
func (m *Model) argumentCandidates(l argLine) []string {
	if choices, ok := argumentChoices[l.name]; ok {
		return choices(m, l)
	}
	return nil
}

// argumentChoices offer each command's arguments.
var argumentChoices = map[string]func(*Model, argLine) []string{
	"rooms": (*Model).roomsCompletions,
	"chat":  (*Model).chatCompletions,
	"ack":   (*Model).ackCompletions,
	"reply": (*Model).replyCompletions, "r": (*Model).replyCompletions,
	"stages": (*Model).sentCompletions, "claims": (*Model).sentCompletions,
	"copy":    (*Model).copyCompletions,
	"diagram": (*Model).diagramCompletions,
	"review":  (*Model).reviewCompletions,
	"reviews": (*Model).reviewsPanelCompletions,
	"pair":    (*Model).pairCompletions,
	"file":    (*Model).fileCompletions,
}

// reviewCompletions offers status and cancel, then the listed review IDs
// after either; for a request, the agents after its TARGET, as typed or
// as @mentions. A TARGET is never completed.
func (m *Model) reviewCompletions(l argLine) []string {
	switch {
	case len(l.words) == 0:
		return withPrefix([]string{"status", "cancel"}, l.current)
	case len(l.words) == 1 && (l.words[0] == "status" || l.words[0] == "cancel"):
		return withPrefix(m.reviewIDs(), l.current)
	case !reviewAgentWord(l.words):
		return nil
	}
	return m.reviewerWords(l.current)
}

// reviewerWords complete a request's AGENT word to every known agent it
// can name: typed as a mention, each ID with one @ before it; typed bare,
// the ID itself, or with an @ before one that starts with @, since the
// parser drops one. An ID with whitespace can't be one word: not offered.
func (m *Model) reviewerWords(current string) []string {
	frag, mention := strings.CutPrefix(current, "@")
	var out []string
	for _, id := range m.agentCandidates(frag) {
		if strings.ContainsFunc(id, unicode.IsSpace) {
			continue
		}
		if mention || strings.HasPrefix(id, "@") {
			id = "@" + id
		}
		if strings.HasPrefix(id, current) {
			out = append(out, id)
		}
	}
	return append(out, m.pairedReviewerWords(current)...)
}

// reviewAgentWord: the word being typed is a request's AGENT, the one after
// its flags and TARGET.
func reviewAgentWord(words []string) bool {
	positional := 0
	for i := 0; i < len(words); i++ {
		switch {
		case flagWords[words[i]]:
			i++ // its value is no position
		case !strings.HasPrefix(words[i], "--"):
			positional++
		}
	}
	return positional == 1
}

// reviewIDs are the listed reviews' IDs, newest first as listed.
func (m *Model) reviewIDs() []string {
	ids := make([]string, 0, len(m.reviews.list))
	for _, r := range m.reviews.list {
		ids = append(ids, r.ID)
	}
	return ids
}

// roomsCompletions are /rooms': rooms and verbs, and as the first word in a team space's
// tab the words for its groups' rooms (#643).
//
// The menu goes room first: /rooms offers the rooms (in a team space's
// tab also groups, and in a paired machine's tab post and leave, for its
// rooms), a room offers its actions, and an action offers what it takes.
// The verb-first forms complete too. The legacy group words (ask,
// withdraw, admit, decline, unoffer) run when typed but aren't offered.
func (m *Model) roomsCompletions(l argLine) []string {
	switch {
	case len(l.words) == 0:
		return withPrefix(slices.Concat(m.menuRooms(), m.groupsWord(), m.hostedWords()), l.current)
	case isRoomsWord(l.words[0]):
		if _, group := roomsSpec(l.words[0]); group {
			return nil
		}
		return m.roomCompletions(l)
	case len(l.words) == 1:
		return withPrefix(m.actionsHere(), l.current)
	}
	return m.roomActionCompletions(l)
}

// menuRooms are the rooms the /rooms menu lists: all but those named like
// a /rooms word, which /rooms open NAME opens, so no entry is two things.
func (m *Model) menuRooms() []string {
	return slices.DeleteFunc(m.roomNames(), isRoomsWord)
}

// hostedWords are what the menu offers for the rooms of the machine whose
// tab this is: post to one, or leave it. A room there is never in the
// list of rooms here, so its word comes first.
func (m *Model) hostedWords() []string {
	if m.conv.selected.isContact() {
		return []string{actionPost, actionLeave}
	}
	return nil
}

// groupsWord is the one group word the menu offers, in a team space's tab.
func (m *Model) groupsWord() []string {
	if m.inSpaceTab() {
		return []string{"groups"}
	}
	return nil
}

// actionsHere are a room's actions this tab can run: offer only in a
// team space's tab.
func (m *Model) actionsHere() []string {
	if m.inSpaceTab() {
		return roomActions
	}
	return slices.DeleteFunc(slices.Clone(roomActions), func(a string) bool { return a == "offer" })
}

// roomActionCompletions complete /rooms ROOM ACTION ... as /rooms ACTION
// ROOM ... does; offer's group is typed.
func (m *Model) roomActionCompletions(l argLine) []string {
	room, action := l.words[0], l.words[1]
	if personAction(action) {
		return m.personChoices(personLine{action, room}, l)
	}
	if action != "add" && action != "remove" {
		return nil
	}
	swapped := l
	swapped.words = append([]string{action, room}, l.words[2:]...)
	local := m.roomCompletions(swapped)
	return append(local, m.remoteChoices(room, action, l)...)
}

// remoteChoices are the paired machines' agents /rooms ROOM add or remove
// can name, as @agent@label, each remembered with the machine it means.
func (m *Model) remoteChoices(room, action string, l argLine) []string {
	choices := m.remoteChoiceMap(roomChange{action: action, room: room})
	typed := map[string]bool{}
	for _, w := range l.words {
		typed[w] = true
	}
	var out []string
	for _, c := range slices.Sorted(maps.Keys(choices)) {
		if !typed[c] && strings.HasPrefix(c, l.current) {
			m.rememberPick(c, choices[c])
			out = append(out, c)
		}
	}
	return out
}

func (m *Model) rememberPick(choice, contact string) {
	if m.roomPicks == nil {
		m.roomPicks = map[string]string{}
	}
	m.roomPicks[choice] = contact
}

func (m *Model) roomCompletions(l argLine) []string {
	if out, ok := m.peopleCompletions(l); ok {
		return out
	}
	switch {
	case len(l.words) == 0:
		return nil
	case len(l.words) == 1:
		return withPrefix(m.roomNames(), l.current)
	case l.words[0] == "delete" || l.words[0] == actionOpen:
		return nil // /rooms delete NAME and /rooms open NAME take nothing more
	}
	room := l.words[1]
	if l.words[0] == "remove" {
		return m.mentionCompletions(l, func(frag string) []string { return withPrefix(m.sortedMembers(room), frag) })
	}
	return m.mentionCompletions(l, func(frag string) []string {
		return slices.DeleteFunc(m.agentCandidates(frag), m.memberOf(room))
	})
}

// mentionCompletions offers "@ID" for an "@fragment" being typed, leaving
// out IDs already on the line and IDs a mention can't carry.
func (m *Model) mentionCompletions(l argLine, source func(string) []string) []string {
	frag, ok := strings.CutPrefix(l.current, "@")
	typed := l.typed()
	if !ok && !firstMention(l, typed) {
		return nil
	}
	var out []string
	for _, id := range source(frag) {
		if !typed[id] && mentionID.MatchString(id) {
			out = append(out, "@"+id)
		}
	}
	return out
}

func (m *Model) roomNames() []string {
	names := make([]string, 0, len(m.rooms))
	for _, r := range m.rooms {
		names = append(names, r.ID)
	}
	slices.Sort(names)
	return names
}

func (m *Model) sortedMembers(room string) []string {
	members := slices.Clone(m.roomInfo(room).Members)
	slices.Sort(members)
	return members
}

// memberOf reports, for use with DeleteFunc, whether an ID is in the room.
func (m *Model) memberOf(room string) func(string) bool {
	members := m.roomInfo(room).Members
	return func(id string) bool { return slices.Contains(members, id) }
}

// firstMention: nothing is typed yet where the first mention goes, so all
// mentions are offered; after one, an @ asks for more, and Enter runs.
func firstMention(l argLine, typed map[string]bool) bool {
	return l.current == "" && len(typed) == 0
}

// chatCompletions offers all and the agents for the first word, and
// mentions after an @.
func (m *Model) chatCompletions(l argLine) []string {
	if strings.HasPrefix(l.current, "@") {
		return m.mentionCompletions(l, m.agentCandidates)
	}
	if len(l.words) > 0 {
		return nil // a conversation is named; only an @ asks for more
	}
	var ids []string
	for _, id := range m.agentCandidates("") {
		if mentionID.MatchString(id) && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	// A name typed out in full is no completion: Tab leaves it as typed.
	return slices.DeleteFunc(withPrefix(append([]string{"all"}, ids...), l.current), func(id string) bool { return id == l.current })
}

// withPrefix keeps the items that start with prefix, in order.
func withPrefix(items []string, prefix string) []string {
	var out []string
	for _, it := range items {
		if strings.HasPrefix(it, prefix) {
			out = append(out, it)
		}
	}
	return out
}

// refreshArgumentPicker opens the argument picker for the word being typed,
// or closes it when there is nothing to offer. It stays shut while the
// cursor is inside the line, so a completion only ever replaces the word at
// the cursor, and after Esc until the text changes.
func (m *Model) refreshArgumentPicker(l argLine) {
	c := &m.compose
	if !m.argumentPickable() {
		c.picker = nil
		return
	}
	items := m.argumentCandidates(l)
	if len(items) == 0 {
		c.picker = nil
		return
	}
	c.picker = &picker{kind: PickerArgument, items: items, selected: c.keptSelection(items, l.current)}
}

// keptSelection highlights the word typed out in full, so Enter takes it
// rather than a longer one; otherwise it keeps the highlighted row while
// the candidates are unchanged, and starts at the top.
func (c *composer) keptSelection(items []string, typed string) int {
	if i := slices.Index(items, typed); typed != "" && i >= 0 {
		return i
	}
	p := c.openPicker(PickerArgument)
	if p == nil || !slices.Equal(p.items, items) {
		return 0
	}
	return p.selected
}

func (m *Model) argumentPickable() bool {
	line := m.compose.cmd
	value := line.input.Value()
	if !line.trusted() || line.input.Position() != len([]rune(value)) {
		return false
	}
	return line.dismissed == nil || *line.dismissed != value
}

// completingArgument is an open argument picker whose highlighted
// candidate isn't the word already typed: Enter then completes it, and a
// word typed out in full and still highlighted runs the line as before.
func (m *Model) completingArgument() bool {
	p := m.compose.openPicker(PickerArgument)
	if p == nil {
		return false
	}
	value := m.compose.cmd.input.Value()
	return p.items[p.selected] != value[strings.LastIndex(value, " ")+1:]
}

// completeArgument replaces the word being typed with the selected
// candidate and a space, or none after a folder whose path goes on; it
// never runs the command.
func (m *Model) completeArgument() {
	c := &m.compose
	p := c.openPicker(PickerArgument)
	if p == nil || !c.cmd.trusted() {
		return
	}
	value := c.cmd.input.Value()
	cut := strings.LastIndex(value, " ") + 1
	picked := p.items[p.selected]
	if m.holdFilePick(picked) {
		return
	}
	if !m.folderPicked(picked) {
		picked += " "
	}
	c.cmd.input.SetValue(value[:cut] + picked)
	c.cmd.input.CursorEnd()
	c.cmd.track(value, false)
	c.picker = nil
	m.refreshCommandPicker() // the next word may have candidates of its own
}

// personChoices are the machines /rooms ROOM add-person or remove-person
// can name, less those already on the line.
func (m *Model) personChoices(pl personLine, l argLine) []string {
	choices := m.personChoiceMap(pl)
	var out []string
	for _, w := range slices.Sorted(maps.Keys(choices)) {
		if !slices.Contains(l.words, w) && strings.HasPrefix(w, l.current) {
			m.rememberPick(w, choices[w]) // the word stays pinned to this machine
			out = append(out, w)
		}
	}
	return out
}

// leaveCompletions offer leave and post, in a paired machine's tab, the
// rooms of its that copies for you came from.
func (m *Model) leaveCompletions(l argLine) []string {
	if len(l.words) != 1 || !m.conv.selected.isContact() {
		return nil
	}
	return withPrefix(m.hostedRooms(m.conv.selected), l.current)
}

// peopleCompletions complete the verb-first people words (#643): leave's
// rooms, and add-person's or remove-person's machines after the room. ok
// is false for any other line.
func (m *Model) peopleCompletions(l argLine) ([]string, bool) {
	verb := firstWord(l)
	switch {
	case verb == actionLeave || verb == actionPost:
		return m.leaveCompletions(l), true
	case personAction(verb) && len(l.words) > 1:
		return m.personChoices(personLine{verb, l.words[1]}, l), true
	}
	return nil, false
}

// firstWord is the line's first word, "" for none.
func firstWord(l argLine) string {
	if len(l.words) == 0 {
		return ""
	}
	return l.words[0]
}
