package chat

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// A ⇄ tab's audience line (#313) is styled in parts, as the local tabs show
// theirs: who the draft goes to in the audience colour, the notes beside it
// quiet, and why it is held in the error colour.

// hintSegment is one part of the audience line and its style.
type hintSegment struct {
	text  string
	style lipgloss.Style
}

// hintSegments is the audience line in parts: a ⇄ tab's styled by part,
// any other one style throughout.
func (m *Model) hintSegments() []hintSegment {
	key := m.conv.selected
	switch {
	case m.compose.cmd != nil:
		return []hintSegment{{m.commandHint(), titleStyle}}
	case key.isContact():
		return m.contactSegments(key)
	case key.isSpace():
		return blockedOr(m.spaceHint())
	}
	a := m.resolveAudience()
	if a.err != "" {
		return []hintSegment{{"✗ " + a.err, blockedStyle}}
	}
	return append(m.audienceSegments(a), hintSegment{m.audienceNotes(a), mutedStyle})
}

// blockedStyle is why a draft can't be sent, in place of the to line (§7).
var blockedStyle = lipgloss.NewStyle()

// blockedOr is the line as one part: gold when it says why the draft
// can't go, else ink.
func blockedOr(text string) []hintSegment {
	if strings.HasPrefix(text, "✗") {
		return []hintSegment{{text, blockedStyle}}
	}
	return []hintSegment{{text, lipgloss.NewStyle()}}
}

// plainSegments is the parts as plain text.
func plainSegments(segs []hintSegment) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString(s.text)
	}
	return b.String()
}

// renderSegments styles each part, cut to width cells with a visible
// ellipsis where the line runs over: the styled line is cut as a whole, so
// the ellipsis shows even when width ends exactly on a part.
func renderSegments(segs []hintSegment, width int) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString(s.style.Render(s.text))
	}
	styled := b.String()
	if ansi.StringWidth(styled) <= width {
		return styled
	}
	return ansi.Truncate(styled, width, "…")
}
