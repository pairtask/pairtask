package chat

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The portion of an inline name or qualifier to the right of the cursor.
// Leave sentence punctuation, whitespace and later lines in the draft.
var mentionTail = regexp.MustCompile(`^[A-Za-z0-9._@-]*`)

// mentionEdit splits the draft around the whole @fragment at the cursor.
type mentionEdit struct {
	before, fragment, after string
	inside                  bool
}

// The editor counts runes within a logical line, not display cells.
func (c *composer) lineToCursor(value string) (offset int, head []rune) {
	tail := value
	for range c.editor.Line() {
		_, tail, _ = strings.Cut(tail, "\n")
	}
	current, _, _ := strings.Cut(tail, "\n")
	line := []rune(current)
	return len(value) - len(tail), line[:min(c.editor.Column(), len(line))]
}

func (c *composer) mentionAtCursor() (mentionEdit, bool) {
	if c.pasted || c.editor.Column() == 0 {
		return mentionEdit{}, false
	}
	value := c.editor.Value()
	offset, head := c.lineToCursor(value)
	start := len(head)
	for start > 0 && !unicode.IsSpace(head[start-1]) {
		start--
	}
	if start == len(head) || head[start] != '@' {
		return mentionEdit{}, false
	}
	left := offset + len(string(head[:start]))
	cursor := offset + len(string(head))
	rest := strings.TrimRight(mentionTail.FindString(value[cursor:]), ".")
	right := cursor + len(rest)
	if c.pastedMention(value[:left], value[left:right]) {
		return mentionEdit{}, false
	}
	return mentionEdit{value[:left], value[left+1 : right], value[right:], right > cursor}, true
}

func (edit mentionEdit) leading() bool {
	return !strings.Contains(edit.before, "\n") && leadingMentions(strings.Fields(edit.before))
}

func (edit mentionEdit) completeName(items []string) bool {
	// A leading name at the end of the draft still takes a pick or a
	// space. Elsewhere Enter sends when the cursor follows a whole name.
	if edit.inside || !slices.Contains(items, edit.fragment) {
		return false
	}
	return edit.after != "" || !edit.leading()
}

// replaceMention restores the logical row even when later lines wrap.
func (c *composer) replaceMention(edit mentionEdit, text string) {
	e := &c.editor
	row := e.Line()
	before := c.beforeEdit(false)
	e.SetValue(edit.before + text + edit.after)
	for e.Line() > row {
		e.CursorStart()
		e.CursorUp()
	}
	prefix := edit.before[strings.LastIndexByte(edit.before, '\n')+1:]
	e.SetCursorColumn(utf8.RuneCountInString(prefix + text))
	c.trackDraft(before, false)
	c.picker = nil
}

// agentCandidates lists agent IDs matching a fragment: online first, then
// agents seen in the conversation. The @all keyword is typed, never picked,
// so an agent named "all" stays distinct from it.
func (m *Model) agentCandidates(fragment string) []string {
	return append(m.onlineIDs(fragment), m.conversationIDs(fragment)...)
}

func (m *Model) onlineIDs(fragment string) []string {
	var ids []string
	for _, a := range m.agents.list {
		ids = append(ids, a.AgentID)
	}
	return pickable(ids, fragment, nil)
}

// conversationIDs lists this machine's agents seen in the loaded
// conversation that aren't online; a paired machine's author is none.
func (m *Model) conversationIDs(fragment string) []string {
	online := map[string]bool{}
	for _, a := range m.agents.list {
		online[a.AgentID] = true
	}
	var ids []string
	for _, e := range m.timeline.order {
		if e.msg.Remote == nil {
			ids = append(ids, e.msg.From)
		}
		ids = append(append(ids, e.msg.To), e.msg.Group...)
	}
	return pickable(ids, fragment, online)
}

// pickable keeps agent IDs that start with fragment, once each, sorted,
// leaving out the broker's own names and anything in skip.
func pickable(ids []string, fragment string, skip map[string]bool) []string {
	seen := map[string]bool{"": true, "*": true, "operator": true}
	for id := range skip {
		seen[id] = true
	}
	var out []string
	for _, id := range ids {
		if seen[id] || !strings.HasPrefix(id, fragment) {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
