package chat

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// One message style for every conversation (the chat design of
// 2026-12-22, §5 and §6): rooms, agents, All, a machine's tab and a space
// draw a message's header, reply, state and grouping with these.

// msgHead is what a message header says.
type msgHead struct {
	sender  string    // who wrote it, as it reads; "you" for this side's person
	you     bool      // the sender is this side's person
	person  bool      // the sender is another machine's person: the blue of "you" (2026-12-23)
	slot    int       // an agent's colour slot plus one; 0 for a name in ink
	machine string    // the sender's machine when it isn't this one, else ""
	to      string    // the recipient, styled; "" when it is for everyone in the open conversation
	at      time.Time // when; zero for none
	seq     uint64    // the message number /reply and friends take; 0 for none
}

// render is "claude-code · machine → codex-1  18:08" in width cells. Too
// long, the machine is cut first, then the recipient; never the sender or
// the time. numbers adds the message's number, muted, at the right.
func (h msgHead) render(width int, numbers bool) string {
	name, when, num := h.namePart(), h.whenPart(), h.numberPart(numbers)
	limit := width // what the left side may use: all, less the number and its gap
	if num != "" {
		limit -= ansi.StringWidth(num) + 2
	}
	machine, to := fitHeadParts(h.machinePart(), h.toPart(), limit-ansi.StringWidth(name)-ansi.StringWidth(when))
	left := name + machine + to + when
	if ansi.StringWidth(left) > limit {
		left = ansi.Truncate(left, max(1, limit), "…") // a sender longer than the pane: the last resort
	}
	if num == "" {
		return left
	}
	gap := width - ansi.StringWidth(left) - ansi.StringWidth(num)
	return left + strings.Repeat(" ", max(2, gap)) + num
}

func (h msgHead) namePart() string {
	switch {
	case h.you:
		return youStyle.Render("you")
	case h.person:
		return youStyle.Render(safe(h.sender))
	case h.slot > 0:
		return slotStyle(h.slot - 1).Bold(true).Render(safe(h.sender))
	}
	return titleStyle.Render(safe(h.sender))
}

func (h msgHead) whenPart() string {
	if h.at.IsZero() {
		return ""
	}
	return "  " + mutedStyle.Render(h.at.Local().Format("15:04"))
}

// numberPart is the muted "#n" while a command takes one, else "".
func (h msgHead) numberPart(numbers bool) string {
	if !numbers || h.seq == 0 {
		return ""
	}
	return mutedStyle.Render(fmt.Sprintf("#%d", h.seq))
}

func (h msgHead) machinePart() string {
	if h.machine == "" {
		return ""
	}
	return mutedStyle.Render(" · " + safe(h.machine))
}

func (h msgHead) toPart() string {
	if h.to == "" {
		return ""
	}
	return " → " + h.to
}

// fitHeadParts cuts the machine, then the recipient, until both fit room.
func fitHeadParts(machine, to string, room int) (string, string) {
	if ansi.StringWidth(machine)+ansi.StringWidth(to) <= room {
		return machine, to
	}
	machine = cutPart(machine, room-ansi.StringWidth(to))
	if ansi.StringWidth(machine)+ansi.StringWidth(to) <= room {
		return machine, to
	}
	return "", cutPart(to, room)
}

// cutPart is part cut with "…" to at most w cells; "" when not even its
// first letters fit.
func cutPart(part string, w int) string {
	if ansi.StringWidth(part) <= w {
		return part
	}
	if w < 5 {
		return ""
	}
	return ansi.Truncate(part, w, "…")
}

// replyRow is "↳ who: first line" in muted, one row cut with "…", the
// Markdown marks removed; "↳ an earlier message" when the parent isn't
// loaded here.
func replyRow(who, text string, known bool, width int) string {
	line := "↳ an earlier message"
	if known {
		first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
		line = "↳ " + who + ": " + plainMarks(inlineSpans(first, false).plain)
	}
	if ansi.StringWidth(line) > width {
		line = ansi.Truncate(line, max(1, width), "…")
	}
	return mutedStyle.Render(line)
}

var markRun = regexp.MustCompile("^#{1,6}\\s+|^>\\s?|^\\s*[-*•]\\s+")

// plainMarks is a line without the block marks the inline parser leaves:
// a heading's #, a quote's >, a list's bullet.
func plainMarks(line string) string {
	return markRun.ReplaceAllString(line, "")
}

// dayRow is the muted row above the first message of an earlier day:
// "Yesterday" or "18 Dec"; "" for today.
func dayRow(at, now time.Time) string {
	at, now = at.Local(), now.Local()
	y1, m1, d1 := at.Date()
	y2, m2, d2 := now.Date()
	switch {
	case y1 == y2 && m1 == m2 && d1 == d2:
		return ""
	case sameDay(at, now.AddDate(0, 0, -1)):
		return "Yesterday"
	}
	return at.Format("2 Jan")
}

// localDay numbers today, so a cache can tell midnight passed.
func localDay(t time.Time) int {
	t = t.Local()
	return t.Year()*1000 + t.YearDay()
}

func sameDay(a, b time.Time) bool {
	y1, m1, d1 := a.Date()
	y2, m2, d2 := b.Date()
	return y1 == y2 && m1 == m2 && d1 == d2
}

// msgGroup is what a message shares with the one before it when its
// header can go: the same sender, machine and recipient, within five
// minutes, not a reply, the same ack state, on the same day.
type msgGroup struct {
	sender, machine, to string
	at                  time.Time
	ack                 string // the ack state of a received message, "" for a sent one
	reply               bool
}

// groupWindow is how close two messages of one sender are to share a header.
const groupWindow = 5 * time.Minute

// continues reports whether next drops its header after prev.
func (prev msgGroup) continues(next msgGroup) bool {
	switch {
	case next.reply, prev.at.IsZero(), next.at.IsZero():
		return false
	case prev.sender != next.sender, prev.machine != next.machine, prev.to != next.to, prev.ack != next.ack:
		return false
	case !sameDay(prev.at.Local(), next.at.Local()):
		return false
	}
	gap := next.at.Sub(prev.at)
	return gap >= 0 && gap <= groupWindow
}

// msgState is a message's delivery state in the words of §6.
type msgState struct {
	queued    string   // "" or why it waits, e.g. "leaves at the next sync"
	unknown   string   // "" or an outcome nobody confirmed, said as such
	delivered []string // who has it, not yet seen
	seen      []string // who read or acknowledged it
	failed    []failedTo
	several   bool // more than one recipient: name who has it
}

// failedTo is one recipient it wasn't sent to, and why.
type failedTo struct{ who, why string }

// render is the state row's text, styled: muted, the failure in red.
func (s msgState) render() string {
	words := nonEmpty(s.seenWords(), s.deliveredWords(), prefixed("queued: ", s.queued), s.unknown)
	parts := make([]string, 0, len(words)+len(s.failed))
	for _, w := range words {
		parts = append(parts, mutedStyle.Render(w))
	}
	for _, f := range s.failed {
		parts = append(parts, redStyle.Render(stateFailWords(f, s.several || len(parts) > 0)))
	}
	return strings.Join(parts, mutedStyle.Render(" · "))
}

func (s msgState) seenWords() string {
	if len(s.seen) == 0 {
		return ""
	}
	return "seen by " + strings.Join(s.seen, ", ")
}

// deliveredWords name who has it when it went to several or some saw it.
func (s msgState) deliveredWords() string {
	if len(s.delivered) == 0 {
		return ""
	}
	if s.several || len(s.seen) > 0 {
		return "delivered to " + strings.Join(s.delivered, ", ")
	}
	return "delivered"
}

// prefixed is prefix and text, or "" without text.
func prefixed(prefix, text string) string {
	if text == "" {
		return ""
	}
	return prefix + text
}

func stateFailWords(f failedTo, named bool) string {
	text := "not sent"
	if named && f.who != "" {
		text += " to " + f.who
	}
	if f.why != "" {
		text += ": " + f.why
	}
	return text
}
