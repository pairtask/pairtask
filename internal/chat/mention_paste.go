package chat

import (
	"slices"
	"unicode/utf8"
)

// A draft begun with a paste already stays literal. For a paste into
// existing text, remember which runes came from the clipboard so moving
// the cursor back over them won't open a picker or take over Enter.
func (c *composer) beforeEdit(paste bool) string {
	if c.slot.mixed == nil && !paste {
		return ""
	}
	return c.editor.Value()
}

func (c *composer) trackDraft(before string, paste bool) {
	if c.slot.mixed == nil && !paste {
		return
	}
	after := c.editor.Value()
	if c.pasted || before == after {
		return
	}
	edit := textEdit{before: []rune(before), after: []rune(after)}
	if c.slot.mixed == nil {
		c.slot.mixed = make([]bool, len(edit.before))
	}
	// If two adjacent words are identical, the unchanged prefix cannot
	// extend past the insertion. The cursor is just after the edit.
	offset, head := c.lineToCursor(after)
	cursor := utf8.RuneCountInString(after[:offset]) + len(head)
	start := cursor - max(0, len(edit.after)-len(edit.before))
	c.slot.mixed = edit.marks(c.slot.mixed, paste, start)
	if !slices.Contains(c.slot.mixed, true) {
		c.slot.mixed = nil
	}
}

func (c *composer) pastedMention(prefix, word string) bool {
	marks := c.slot.mixed
	if marks == nil {
		return false
	}
	start := utf8.RuneCountInString(prefix)
	end := start + utf8.RuneCountInString(word)
	return end > len(marks) || slices.Contains(marks[start:end], true)
}
