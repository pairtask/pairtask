package chat

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// The colours (the chat design of 2026-12-22, §1): explicit tokens instead
// of faint text, which some terminals draw at about 3:1 on black. Ink is
// the terminal's own foreground and the background is never painted. Dark
// unless the terminal reports a light background.
type palette struct {
	muted, line, sel, code, green, gold, red, you string
	// names are the slot colours senders' names take (name_slots.go):
	// teal, violet, rose, olive, sand, orchid. Siamion, 2026-12-23, on a
	// chat without them: "i can not see who writes what". None sits near
	// gold, red, green or the blue of "you": those keep their meanings.
	names [nameSlots]string
}

var (
	darkPalette = palette{muted: "#9A9FA4", line: "#3A3C40", sel: "#313337", code: "#2A2C2F", green: "#5DBB8A", gold: "#E0A54A", red: "#F2877C", you: "#87AFD7",
		names: [nameSlots]string{"#6CC4C1", "#B7A1EA", "#EC8FA9", "#B5C26B", "#CDB48C", "#D48FD8"}}
	lightPalette = palette{muted: "#64696F", line: "#E3E3DF", sel: "#EAEAE6", code: "#F1F1EE", green: "#2F7A56", gold: "#8A5200", red: "#A8281C", you: "#2F6690",
		names: [nameSlots]string{"#1F7A78", "#6B4FB8", "#B03A62", "#5F6E14", "#7A5F2E", "#8E3E94"}}
)

// theme is the palette in use.
var theme = darkPalette

func init() { applyTheme(darkPalette) }

func fg(c string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(c)) }

// applyTheme sets every shared style from p. Each state still reads
// without colour (NO_COLOR, 16 colours): "!N", "●", "▌", "not sent" and
// bold carry it.
func applyTheme(p palette) {
	theme = p
	mutedStyle = fg(p.muted)
	ruleStyle = fg(p.line)
	fenceStyle = fg(p.muted)
	inputMuted = fg(p.muted)
	inputPlaceholder = fg(p.muted)
	codeStyle = lipgloss.NewStyle().Background(lipgloss.Color(p.code))
	youStyle = fg(p.you).Bold(true)
	cardEdge = fg(p.you)
	cardTitle = fg(p.you).Bold(true)
	errStyle = fg(p.red).Bold(true)
	redStyle = fg(p.red)
	needStyle = fg(p.gold).Bold(true)
	queueStyle = fg(p.gold)
	goldStyle = fg(p.gold)
	everyoneStyle = fg(p.gold).Bold(true)
	doneStyle = fg(p.green)
	pickStyle = lipgloss.NewStyle().Background(lipgloss.Color(p.sel))
	neededGutter = needStyle.Render("▌") + " "
	applyNavTheme(p)
	blockedStyle = fg(p.gold).Bold(true)
	// No bands (§4, §7): the top line and the footer are text on the
	// terminal's own background, in either palette.
	bandStyle = lipgloss.NewStyle()
	bandTitle = lipgloss.NewStyle().Bold(true)
	bandMuted = fg(p.muted)
	bandCmd = fg(p.muted)
	bandWarn = fg(p.gold).Bold(true)
	bandCut = fg(p.gold)
}

// applyNavTheme gives the sidebar the same tokens: green only for the
// connected dot, gold for what waits, the open row on sel.
func applyNavTheme(p palette) {
	navUp = fg(p.green)
	navDown = fg(p.muted)
	navAway = fg(p.gold)
	navCodex = lipgloss.NewStyle()
	navPick = lipgloss.NewStyle().Background(lipgloss.Color(p.sel))
	navHint = lipgloss.NewStyle().Background(lipgloss.Color(p.sel))
	navUnread = lipgloss.NewStyle()
	navRule = fg(p.line)
}

// Extra tokens the older styles had no name for.
var (
	redStyle  = fg(darkPalette.red)
	goldStyle = fg(darkPalette.gold)
	// A card's frame and its title.
	cardEdge  = fg(darkPalette.you)
	cardTitle = fg(darkPalette.you).Bold(true)
)

// themeUpdate takes the terminal's reported background: a light one
// switches to the light palette, and the input fields restyle with it.
func (m *Model) themeUpdate(msg tea.BackgroundColorMsg) {
	p := darkPalette
	if !msg.IsDark() {
		p = lightPalette
	}
	if p == theme {
		return
	}
	applyTheme(p)
	m.restyleInputs()
	m.dropRenderCaches()
}

// dropRenderCaches forgets every row drawn in the old palette, so nothing
// on screen keeps its colours after a switch.
func (m *Model) dropRenderCaches() {
	for _, e := range m.timeline.entries {
		e.header, e.body, e.status = nil, nil, nil
	}
	for _, t := range m.contacts.threads {
		t.render, t.bodies = nil, nil
	}
}

// restyleInputs gives the composer and an open command line the styles of
// the palette now in use.
func (m *Model) restyleInputs() {
	m.compose.restyle()
	for _, v := range m.conv.saved { // each conversation keeps its own draft
		v.compose.restyle()
	}
}

func (c *composer) restyle() {
	c.editor.SetStyles(editorStyles())
	if c.cmd != nil {
		c.cmd.input.SetStyles(commandStyles())
	}
}
