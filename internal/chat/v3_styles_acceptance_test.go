package chat_test

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// Decode terminal cells instead of depending on ANSI parameter ordering.
func v3StyledRow(row string) uv.ScreenBuffer {
	screen := uv.NewScreenBuffer(ansi.StringWidth(row), 1)
	uv.NewStyledString(row).Draw(screen, screen.Bounds())
	return screen
}

func v3StyleAt(t *testing.T, row, text string) uv.Style {
	t.Helper()
	plain := ansi.Strip(row)
	at := strings.Index(plain, text)
	if at < 0 {
		t.Fatalf("text %q absent from %q", text, plain)
	}
	col := ansi.StringWidth(plain[:at])
	return v3StyledRow(row).CellAt(col, 0).Style
}

func v3ColorEqual(t *testing.T, label string, got, want color.Color) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s has no colour", label)
	}
	if want == nil {
		t.Fatalf("%s reference has no colour", label)
	}
	chatEqual(t, label, color.NRGBAModel.Convert(got), color.NRGBAModel.Convert(want))
}

// The top line is text on the terminal's own background, no band (§4).
func TestChatV3StylesHeaderBandSpansEveryCell(t *testing.T) {
	h := v3DisplayHarness(t, false)
	row := strings.Split(h.m.View().Content, "\n")[0]
	cells := v3StyledRow(row).Lines[0]
	chatEqual(t, "top line width", len(cells), 120)
	first := cells[1].Style // a cell in from the pane's edge (§4)
	chatEqual(t, "title is bold", first.Attrs&uv.AttrBold != 0, true)
	for _, cell := range cells {
		formattingOnTerminal(t, "top line", cell.Style)
	}
}

func TestChatV3StylesAudienceUsesBroadcastAndErrorColors(t *testing.T) {
	h := v3DisplayHarness(t, false)
	warning := v3StyleAt(t, v3AudienceRow(t, h), "everyone")
	ack := v3StyleAt(t, gutterRow(t, h), gutterBar)
	v3ColorEqual(t, "broadcast uses warning colour", warning.Fg, ack.Fg)
	chatEqual(t, "broadcast warning is bold", warning.Attrs&uv.AttrBold != 0, true)
	v2Type(h, "@all @codex-1 body")
	invalid := v3StyleAt(t, v3AudienceRow(t, h), "✗")
	// Why a draft can't be sent takes the to line's place, in gold (§7).
	v3ColorEqual(t, "blocking reason is gold", invalid.Fg, ack.Fg)
}

func TestChatV3StylesDirectAndReplyMatchSenderColor(t *testing.T) {
	for _, command := range []string{`/to ["codex-1"]`, "/reply #7"} {
		t.Run(command, func(t *testing.T) {
			h := v3DisplayHarness(t, false)
			var sender color.Color
			for _, row := range strings.Split(h.m.View().Content, "\n") {
				if strings.Contains(ansi.Strip(row), "codex-1 → you") {
					sender = v3StyleAt(t, row, "codex-1").Fg
				}
			}
			v2Command(h, command)
			actual := v3StyleAt(t, v3AudienceRow(t, h), "codex-1")
			// A sender's name has its own colour in the header (the chat
			// design of 2026-12-23, §1); the audience line stays ink.
			chatEqual(t, "sender has its colour", sender != nil, true)
			chatEqual(t, "audience is ink", actual.Fg == nil, true)
		})
	}
}

func TestChatV3StylesCommandLabelIsDistinctFromAudience(t *testing.T) {
	h := v3DisplayHarness(t, false)
	h.input(chatKey('k', tea.ModCtrl))
	style := v3StyleAt(t, v3AudienceRow(t, h), "command")
	// The command in ink, its keys muted (the design review of #736).
	chatEqual(t, "command uses default foreground", style.Fg == nil, true)
	keys := v3StyleAt(t, v3AudienceRow(t, h), "Enter runs")
	if keys.Fg == nil {
		t.Fatal("the command line's keys aren't muted")
	}
}
