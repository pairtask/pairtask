package chat

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// copyLayout distinguishes display indentation and soft wraps from
// the text and newlines the operator selects.
type copyLayout struct {
	indent, hiddenRows int
	gap                string
	wrapped            bool
}

func plainRows(parts []string) []renderLine {
	rows := make([]renderLine, len(parts))
	for i, part := range parts {
		rows[i].text = part
	}
	return rows
}

func rowTexts(rows []renderLine) []string {
	parts := make([]string, len(rows))
	for i, row := range rows {
		parts[i] = row.text
	}
	return parts
}

func (l renderLine) withWrap(i, indent int, gap string) renderLine {
	if i > 0 {
		l.clipboard = copyLayout{wrapped: true, gap: gap, indent: indent}
	}
	return l
}

// wrapCursor tracks the byte offset through a line's unwrapped text.
type wrapCursor struct {
	text string
	end  int
}

// take locates a visible part and returns the intervening text. Word
// wrapping can omit spaces. A hard wrap has no gap.
func (c *wrapCursor) take(part string) (start int, gap string) {
	start = c.end
	if i := strings.Index(c.text[c.end:], part); i >= 0 {
		start += i
	}
	gap = c.text[c.end:start]
	c.end = min(len(c.text), start+len(part))
	return start, gap
}

func wrappedRows(text string, parts []string, in indent) []renderLine {
	cursor := wrapCursor{text: ansi.Strip(text)}
	rows := make([]renderLine, 0, len(parts))
	col := 0
	for i, part := range parts {
		plain := ansi.Strip(part)
		_, gap := cursor.take(plain)
		col += ansi.StringWidth(gap)
		row := renderLine{col: col, text: string(in) + part, clipboard: copyLayout{indent: len(in)}}
		rows = append(rows, row.withWrap(i, len(in), gap))
		col += ansi.StringWidth(plain)
	}
	return rows
}
