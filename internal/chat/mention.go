package chat

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// mentionEdit splits the draft around the @fragment ending at the cursor.
// Keep the suffix verbatim, including whitespace, punctuation and later lines.
type mentionEdit struct {
	before, fragment, after string
}

func (c *composer) mentionAtCursor() (mentionEdit, bool) {
	if c.pasted || c.editor.Column() == 0 {
		return mentionEdit{}, false
	}
	value := c.editor.Value()
	tail := value
	for range c.editor.Line() {
		_, tail, _ = strings.Cut(tail, "\n")
	}
	current, _, _ := strings.Cut(tail, "\n")
	line := []rune(current)
	head := line[:min(c.editor.Column(), len(line))]
	start := len(head)
	for start > 0 && !unicode.IsSpace(head[start-1]) {
		start--
	}
	if start == len(head) || head[start] != '@' {
		return mentionEdit{}, false
	}
	// The editor counts runes within a logical line, not display cells.
	offset := len(value) - len(tail)
	left := offset + len(string(head[:start]))
	right := offset + len(string(head))
	return mentionEdit{value[:left], value[left+1 : right], value[right:]}, true
}

func (edit mentionEdit) leading() bool {
	return !strings.Contains(edit.before, "\n") && leadingMentions(strings.Fields(edit.before))
}

func (edit mentionEdit) completeBodyName(items []string) bool {
	return edit.after == "" && len(items) == 1 && items[0] == edit.fragment && !edit.leading()
}

// replaceMention restores the logical row even when later lines wrap.
func (c *composer) replaceMention(edit mentionEdit, text string) {
	e := &c.editor
	row := e.Line()
	e.SetValue(edit.before + text + edit.after)
	for e.Line() > row {
		e.CursorStart()
		e.CursorUp()
	}
	prefix := edit.before[strings.LastIndexByte(edit.before, '\n')+1:]
	e.SetCursorColumn(utf8.RuneCountInString(prefix + text))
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

// conversationIDs lists agents seen in the loaded conversation that aren't online.
func (m *Model) conversationIDs(fragment string) []string {
	online := map[string]bool{}
	for _, a := range m.agents.list {
		online[a.AgentID] = true
	}
	var ids []string
	for _, e := range m.timeline.order {
		ids = append(append(ids, e.msg.From, e.msg.To), e.msg.Group...)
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
