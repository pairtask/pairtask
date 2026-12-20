package chat

import (
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Message text is rendered with a small, fixed subset of Markdown: headings,
// list items with a hanging indent, pipe tables, fenced code, and inline
// links, `code`, **bold** / __bold__, *italic* / _italic_ and <u>underline</u>.
// Markers that don't balance within a line stay literal; nothing else is
// interpreted. Every source line keeps one logical line number (src), so
// resize anchors and /find offsets still point into the original text.

var (
	boldStyle      = lipgloss.NewStyle().Bold(true)
	italicStyle    = lipgloss.NewStyle().Italic(true)
	underlineStyle = lipgloss.NewStyle().Underline(true)
	codeStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("73")) // teal
	fenceStyle     = lipgloss.NewStyle().Faint(true)

	headingMark = regexp.MustCompile(`^#{1,6}\s+`)
	listMark    = regexp.MustCompile(`^(\s*)([-*•]|\d{1,3}[.)])\s+`)
	tableSep    = regexp.MustCompile(`^\s*\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?\s*$`)
)

// formatBody lays out a message's text as wrapped, styled lines.
func (b *lineBuilder) formatBody(text string, width int) {
	lines := messageText(text).lines()
	f := formatter{b: b, width: width}
	if !b.inert {
		f.diagrams = b.diagramViews(lines.diagrams())
	}
	for i := 0; i < len(lines); i++ {
		i = f.line(lines, i)
	}
}

type formatter struct {
	b        *lineBuilder
	width    int
	fenced   bool                // inside ``` … ```
	blank    bool                // the previous rendered row was blank
	diagrams map[int]diagramView // by opening fence line
}

// line renders lines[i] (and, for a table, the rows that follow it) and
// returns the index of the last line consumed.
func (f *formatter) line(lines []string, i int) int {
	line := lines[i]
	switch {
	case sourceLine(line).isFence():
		return f.fence(i)
	case f.fenced:
		f.code(line)
	case strings.TrimSpace(line) == "":
		f.blankRow()
	case i+1 < len(lines) && isTableRow(line) && tableSep.MatchString(lines[i+1]):
		f.blank = false
		return f.table(lines, i)
	default:
		f.blank = false
		f.text(line)
	}
	return i
}

// fence toggles code and returns the last line consumed. A diagram's opening
// fence keeps its source slot for a one-row label, cut to the width; a
// diagram drawn as text then takes the rest of the block.
func (f *formatter) fence(i int) int {
	view, ok := f.diagrams[i]
	if !ok {
		f.fenced = !f.fenced
		f.b.skip()
		return i
	}
	f.blank = false
	if d, ok := f.b.renders.renderable(view.d); ok && d.cells <= f.width-len(body) {
		f.label(view, true)
		f.drawing(view.d, d)
		return view.d.close
	}
	f.fenced = true
	f.label(view, false)
	return i
}

// codeIndent is the body indent, narrowed so a code or label row keeps at
// least one column at any width.
func (f *formatter) codeIndent() indent {
	return body[:min(len(body), max(0, f.width-1))]
}

func (f *formatter) blankRow() {
	if f.blank {
		f.b.lines[len(f.b.lines)-1].clipboard.hiddenRows++
		f.b.skip() // collapsed: the source line still counts
		return
	}
	f.blank = true
	f.b.add([]string{""}, body)
}

// code renders one fenced line verbatim, hard-wrapped so nothing is lost;
// offsets come from the plain parts, the style is applied after.
func (f *formatter) code(line string) {
	f.blank = false
	plain := safeText(line)
	in := f.codeIndent()
	parts := strings.Split(ansi.Hardwrap(plain, max(1, f.width-len(in)), true), "\n")
	cursor := wrapCursor{text: plain}
	for i, part := range parts {
		at, gap := cursor.take(part)
		row := renderLine{id: f.b.id, src: f.b.src, col: at, text: string(in) + fenceStyle.Render(part), clipboard: copyLayout{indent: len(in)}}
		f.b.lines = append(f.b.lines, row.withWrap(i, len(in), gap))
	}
	f.b.src++
}

// text renders a heading, a list item or a paragraph line with inline styles.
func (f *formatter) text(line string) {
	if m := headingMark.FindString(line); m != "" {
		f.styledLine(line[len(m):], lead{skip: len(m)}, boldStyle)
		return
	}
	if m := listMark.FindString(line); m != "" {
		f.styledLine(line[len(m):], f.listLead(m), lipgloss.NewStyle())
		return
	}
	f.styledLine(line, lead{}, lipgloss.NewStyle())
}

// lead is what precedes a line's text: the marker shown on the first visual
// row, the hanging indent on the following rows, and how many source bytes
// the marker took.
type lead struct {
	first, rest string
	skip        int
}

// listLead keeps the marker visible, controls escaped, and bounds a deep
// indentation so the text keeps at least half the width.
func (f *formatter) listLead(marker string) lead {
	first := safeText(marker)
	limit := max(2, (f.width-len(body))/2)
	if w := ansi.StringWidth(first); w > limit {
		first = strings.TrimLeft(first, " ")
		if ansi.StringWidth(first) > limit {
			first = ansi.Truncate(first, limit, "")
		}
	}
	return lead{first: first, rest: strings.Repeat(" ", ansi.StringWidth(first)), skip: len(marker)}
}

func (f *formatter) inline(text string) inline {
	in := inlineSpans(text)
	if f.b.links {
		in.linkLimit = 2083 // OSC 8 URI limit in VTE and iTerm2
	}
	return in
}

// styledLine wraps the plain text of a line and prefixes the visual rows with
// the lead; col offsets point into the source line, marker included.
func (f *formatter) styledLine(text string, l lead, base lipgloss.Style) {
	in := f.inline(text)
	avail := max(1, f.width-len(body)-ansi.StringWidth(l.first))
	cursor, parts := in.wrapAt(avail)
	for i, part := range parts {
		at, gap := cursor.take(part)
		prefix := l.rest
		if i == 0 {
			prefix = l.first
		}
		row := renderLine{id: f.b.id, src: f.b.src, col: l.skip + in.origin(at), text: string(body) + prefix + in.render(segment{at, cursor.end}, base), clipboard: copyLayout{indent: len(body)}}
		f.b.lines = append(f.b.lines, row.withWrap(i, len(body)+ansi.StringWidth(prefix), gap))
	}
	f.b.src++
}

// skip consumes a source line that renders nothing.
func (b *lineBuilder) skip() { b.src++ }
