package chat

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Enter never runs a command line still lacking the word it needs, nor
// drops it: it offers that word's choices in the picker, or, with none,
// keeps the line and says what is missing. A complete line runs.

// bareMenus are commands that run nothing bare: Enter offers their first
// word instead.
var bareMenus = map[string]bool{"ack": true, "rooms": true, "review": true, "chat": true, "reply": true, "file": true}

// nothingToChoose says, for a command with a reason of its own, why there
// is nothing to pick.
var nothingToChoose = map[string]string{"ack": "nothing to acknowledge", "reply": "no received message to reply to here; give #n"}

// runIfComplete runs the line Enter just completed, when the pick made it
// whole; otherwise the next word's choices stay offered, or the line says
// what it still lacks. Tab only completes, and never comes here.
func (m *Model) runIfComplete() tea.Cmd {
	if cmd, handled := m.awaitsWord(); handled {
		return cmd
	}
	name, rest, _ := strings.Cut(strings.TrimSpace(m.compose.cmd.input.Value()), " ")
	c, _ := lookupCommand(argument(name))
	arg := argument(strings.TrimSpace(rest))
	if c.run == nil {
		return nil
	}
	if m.incomplete(c, arg) {
		if m.compose.openPicker(PickerArgument) == nil {
			m.status = m.missing(c, arg)
		}
		return nil
	}
	if note := secondEnter(c, arg); note != "" {
		m.status = note // the pick only filled the line; the next Enter is the decision
		return nil
	}
	return m.runCommandLine()
}

// secondEnter: a line a pick just completed that must not run on the same
// Enter, because running it trusts what was picked (#636); the note says
// what the next Enter does; nor does a pick send a file (#690). "" for
// any other line.
func secondEnter(c command, arg argument) string {
	if c.name == "file" {
		return fileSecondEnter(arg)
	}
	if c.name != "pair" {
		return ""
	}
	// The words as the command reads them, however they are spaced.
	words := strings.Fields(string(arg))
	if len(words) < 2 {
		return ""
	}
	if word, _ := personKeyWord(pairWords(words)); word != pairTasksTrust {
		return ""
	}
	return "check the whole key against your own, then press Enter to trust it and allow tasks"
}

// incomplete: the line still lacks a word, or a choice its command needs.
func (m *Model) incomplete(c command, arg argument) bool {
	return lacksWord(c, arg) || m.choiceRequired(c)
}

// choiceRequired: the line parses, but its command can't run without one
// of the choices now offered, such as which diagram of a message holding
// several.
func (m *Model) choiceRequired(c command) bool {
	need, ok := requiredChoices[c.name]
	if !ok {
		return false
	}
	l, _ := m.argumentLine()
	return need(m, l)
}

// requiredChoices are the commands with such a word.
var requiredChoices = map[string]func(*Model, argLine) bool{
	"diagram": func(m *Model, l argLine) bool { return len(l.words) == 1 && len(m.diagramCompletions(l)) > 0 },
	"file":    func(_ *Model, l argLine) bool { return folderArg(strings.Fields(l.rest)) },
}

// offersWord handles Enter on a line lacking its word; false lets the line
// run.
func (m *Model) offersWord(c command, arg argument) bool {
	if !lacksWord(c, arg) {
		return false
	}
	line := m.compose.cmd
	value := line.input.Value()
	l, _ := splitArgLine(strings.TrimRight(value, " ") + " ")
	if len(m.argumentCandidates(l)) == 0 {
		m.status = m.missing(c, arg)
		return true
	}
	if !strings.HasSuffix(value, " ") {
		line.input.SetValue(value + " ")
		line.input.CursorEnd()
		line.track(value, false)
	}
	line.dismissed = nil
	m.refreshCommandPicker()
	return true
}

// lacksWord: the command refuses the line as it is, or runs nothing bare.
// A secret command whose secret is on the line runs, to be refused and
// cleared as before.
func lacksWord(c command, arg argument) bool {
	if c.secret && secretTyped(arg) {
		return false
	}
	if bareMenus[c.name] && arg.empty() {
		return true
	}
	return c.check(arg) != nil
}

// secretTyped: a redemption with its code on the line.
func secretTyped(arg argument) bool {
	fields := strings.Fields(string(arg))
	return len(fields) >= 3 && fields[0] == "redeem"
}

// missing says what the line lacks: /file's own reason when it has one.
func (m *Model) missing(c command, arg argument) string {
	if c.name == "file" {
		if note := m.fileMissing(arg); note != "" {
			return note
		}
	}
	return missingWord(c, arg)
}

// missingWord says what the line lacks.
func missingWord(c command, arg argument) string {
	if reason, ok := nothingToChoose[c.name]; ok {
		return reason
	}
	if err := c.check(arg); err != nil {
		return "/" + c.name + " " + err.Error()
	}
	return "/" + c.name + " " + c.usage
}
