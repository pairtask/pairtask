package chat_test

import (
	"image/color"
	"math"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"strings"
)

func formattingLuminance(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	linear := func(v uint32) float64 {
		x := float64(v) / 65535
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
}

func formattingReadableStyle(t *testing.T, label string, style uv.Style) {
	t.Helper()
	if style.Fg == nil || style.Bg == nil {
		t.Fatalf("%s needs an explicit foreground/background pair", label)
	}
	chatEqual(t, label+" must not be faint", style.Attrs&uv.AttrFaint != 0, false)
	fg, bg := formattingLuminance(style.Fg), formattingLuminance(style.Bg)
	contrast := (math.Max(fg, bg) + 0.05) / (math.Min(fg, bg) + 0.05)
	if contrast < 4.5 {
		t.Fatalf("%s contrast %.2f, want at least 4.5", label, contrast)
	}
}

// formattingOnTerminal: text on the terminal's own background (§1, §4,
// §7): no band, never faint, and an explicit colour reads at 4.5:1 or more
// on the dark palette's black.
func formattingOnTerminal(t *testing.T, label string, style uv.Style) {
	t.Helper()
	if style.Bg != nil {
		t.Fatalf("%s paints a background", label)
	}
	chatEqual(t, label+" must not be faint", style.Attrs&uv.AttrFaint != 0, false)
	if style.Fg == nil {
		return // the terminal's own ink
	}
	fg := formattingLuminance(style.Fg)
	if contrast := (fg + 0.05) / 0.05; contrast < 4.5 {
		t.Fatalf("%s contrast %.2f on black, want at least 4.5", label, contrast)
	}
}

// formattingSelectedStyle: a selection is the sel band of the chat
// design (§1) under the terminal's own ink, never faint.
func formattingSelectedStyle(t *testing.T, label string, style uv.Style) {
	t.Helper()
	if style.Bg == nil {
		t.Fatalf("%s has no selection band", label)
	}
	chatEqual(t, label+" must not be faint", style.Attrs&uv.AttrFaint != 0, false)
}

func formattingWarningStyle(t *testing.T, style uv.Style) {
	t.Helper()
	formattingOnTerminal(t, "warning", style)
	if style.Fg == nil {
		t.Fatal("warning has no colour")
	}
	c := color.NRGBAModel.Convert(style.Fg).(color.NRGBA)
	chatEqual(t, "warning retains a warm distinct colour", c.R >= c.G && c.G > c.B, true)
	chatEqual(t, "warning remains bold", style.Attrs&uv.AttrBold != 0, true)
}

func TestChatFormattingHighlightedCommandExplanationHasReadableContrast(t *testing.T) {
	h := v3DisplayHarness(t, false)
	h.input(tea.WindowSizeMsg{Width: 150, Height: 30})
	h.input(chatKey('k', tea.ModCtrl))
	chooseCommand(h, "ack")
	row := formattingRow(t, h, "acknowledge:")
	label := v3StyleAt(t, row, "/ack")
	explanation := v3StyleAt(t, row, "acknowledge:")
	formattingSelectedStyle(t, "selected command", label)
	formattingSelectedStyle(t, "selected explanation", explanation)
	chatEqual(t, "selected explanation keeps the label's ink", explanation.Fg == nil, label.Fg == nil)
	v3ColorEqual(t, "selected explanation background", explanation.Bg, label.Bg)
}

func TestChatFormattingHeaderAndFooterHaveReadableContrast(t *testing.T) {
	h := v3DisplayHarness(t, false)
	top := formattingRow(t, h, "every room and direct message")
	formattingOnTerminal(t, "top line name", v3StyleAt(t, top, "All"))
	formattingOnTerminal(t, "top line facts", v3StyleAt(t, top, "every room"))
	formattingOnTerminal(t, "footer", v3StyleAt(t, footerRow(h), "agents online"))
}

func TestChatFormattingSelectedConversationUsesReadableBand(t *testing.T) {
	h := v3DisplayHarness(t, false)
	for _, name := range []string{"All", "codex-1"} {
		if name != "All" {
			v2Command(h, "/chat "+name)
		}
		h.input(chatKey('g', tea.ModCtrl)) // the open conversation is Go to's highlighted row (§3)
		var row string
		for _, r := range strings.Split(h.m.View().Content, "\n") {
			if strings.Contains(ansi.Strip(r), " "+name) && strings.Contains(r, "48;2;49;51;55") {
				row = r
			}
		}
		if row == "" {
			t.Fatalf("%s isn't highlighted in Go to", name)
		}
		formattingSelectedStyle(t, "selected conversation "+name, v3StyleAt(t, row, name))
		h.input(chatKey(tea.KeyEscape, 0))
	}
}
