package chat

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// The footer (the chat design of 2026-12-22, §7): one row, no band. Left,
// what applies: a problem, what waits for your acknowledgment, the files
// notice, else how many agents are online. Right, the keys. When room runs
// out whole parts go, in order: the agents count, "Enter send",
// "/ commands"; "F1 help" always stays.

// footerHints are the keys at the footer's right.
var footerHints = []string{"Enter send", "/ commands", "F1 help"}

// footer is the footer row at innerWidth.
func (m *Model) footer() string {
	w := m.innerWidth()
	f := footerParts{files: m.fileButton(), narrow: !m.sidebarShown()}
	f.actions, f.facts = m.footerSections()
	m.filesAt = [2]int{}
	for drop := 0; drop <= 3; drop++ {
		if row, ok := m.footerAt(f, drop, w); ok || drop == 3 {
			return row
		}
	}
	return ""
}

// footerParts are what the footer's left side may show.
type footerParts struct {
	actions []string
	facts   string
	files   string
	narrow  bool // without the sidebar the keys go before the agents count (§8)
}

// keysDropped and factsKept are what drop steps leave: wide, the agents
// count goes first, then a hint a step; narrow, the hints go first.
func (f footerParts) keysDropped(drop int) int {
	if f.narrow {
		return min(drop, 2)
	}
	return max(0, min(drop-1, 2))
}

func (f footerParts) factsKept(drop int) bool {
	if f.narrow {
		return drop < 3
	}
	return drop == 0
}

// footerAt is the footer after drop steps, and whether it fits; the last
// step always does, its left side cut to leave F1 help its room.
func (m *Model) footerAt(f footerParts, drop, w int) (string, bool) {
	right := footerKeys(f.keysDropped(drop))
	room := w - ansi.StringWidth(right) - 2
	left, at := f.join(drop)
	used := ansi.StringWidth(left)
	if used > room && drop < 3 {
		return "", false
	}
	if used > room {
		left, at, used = fitLeft(left, at, room)
	}
	if at[1] > 0 {
		m.filesAt = [2]int{at[0] + 1, at[1] + 1} // the footer sits a cell in
	}
	return left + strings.Repeat(" ", max(2, w-used-ansi.StringWidth(right))) + right, true
}

// footerKeys are the hints left with the first dropped of them gone.
func footerKeys(dropped int) string {
	return bandMuted.Render(strings.Join(footerHints[dropped:], " · "))
}

// join is the left side's parts joined, and where the files notice sits.
func (f footerParts) join(drop int) (string, [2]int) {
	parts := slices.Clone(f.actions)
	if f.files != "" {
		parts = append(parts, f.files)
	}
	if f.factsKept(drop) && f.facts != "" {
		parts = append(parts, f.facts)
	}
	left, used, at := "", 0, [2]int{}
	for _, part := range parts {
		part, joiner := splitBreak(part, left == "")
		start := used + ansi.StringWidth(joiner)
		if f.files != "" && part == f.files {
			at = [2]int{start, start + ansi.StringWidth(part)}
		}
		left, used = left+bandMuted.Render(joiner)+part, start+ansi.StringWidth(part)
	}
	return left, at
}

// splitBreak is a part and what joins it to the one before: a rule for a
// part a sectionBreak starts (#673), else a dot; nothing for the first.
func splitBreak(part string, first bool) (string, string) {
	rest, broken := strings.CutPrefix(part, sectionBreak)
	switch {
	case first:
		return rest, ""
	case broken:
		return rest, "  │  "
	}
	return rest, " · "
}

// fitLeft cuts the left side to room cells. With the files notice in it,
// "F2 Files" stays whole at the end, the parts before it cut: the shortcut
// is the way to the files.
func fitLeft(left string, at [2]int, room int) (string, [2]int, int) {
	if at[1] == 0 {
		room = max(0, room)
		return ansi.Truncate(left, room, "…"), at, min(room, ansi.StringWidth(left))
	}
	short := needStyle.Render("F2 Files")
	before := ansi.Truncate(left, at[0], "")
	if keep := max(0, room-ansi.StringWidth(short)); ansi.StringWidth(before) > keep {
		before = ansi.Truncate(before, max(0, keep-1), "…") + " "
	}
	start := ansi.StringWidth(before)
	return before + short, [2]int{start, start + ansi.StringWidth(short)}, start + ansi.StringWidth(short)
}

// footerSections are the footer's left side (§7): what asks for something
// (a problem, then the reminders) and how many agents are online. With
// /agents open, its counts and the connection instead (#673).
func (m *Model) footerSections() ([]string, string) {
	if m.panel != nil && m.panel.kind == panelAgents {
		return m.agentsFooter(), ""
	}
	var parts []string
	if problem := m.problem(); problem != "" {
		parts = append(parts, bandCut.Render(problem))
	}
	return append(parts, m.reminders()...), bandMuted.Render(m.facts())
}
