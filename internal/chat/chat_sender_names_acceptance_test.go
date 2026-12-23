package chat_test

import (
	"image/color"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func TestChatSenderNamesSeparateNarrowRoomBodyFromHeader(t *testing.T) {
	linkTerminal(t)
	const target = "https://example.test/a"
	message := designContactRow()
	message.Text = "## Build report\n\n[artifact](" + target + ")\n\n```\noutput\n```\n\n| Result | Detail |\n| --- | --- |\n| passed | wrapped result |"
	h := designRoom(t, designRoomInbound(message))
	for _, profile := range []struct {
		name  string
		value colorprofile.Profile
		hues  bool
	}{
		{"truecolor", colorprofile.TrueColor, true},
		{"16 colors", colorprofile.ANSI, false},
		{"no color", colorprofile.ASCII, false},
	} {
		t.Run(profile.name, func(t *testing.T) {
			h.input(tea.ColorProfileMsg{Profile: profile.value})
			h.input(tea.BackgroundColorMsg{Color: color.Black})
			header := formattingRow(t, h, "builder · bob-sandbox")
			name := v3StyleAt(t, header, "builder")
			chatEqual(t, "sender bold", name.Attrs&uv.AttrBold != 0, true)
			chatEqual(t, "sender hue", name.Fg != nil, profile.hues)
			nameColumn := strings.Index(ansi.Strip(header), "builder")
			for _, marker := range []string{"Build report", "artifact", "output", "Result"} {
				line := ansi.Strip(formattingRow(t, h, marker))
				chatEqual(t, marker+" is under the header", len(line)-len(strings.TrimLeft(line, " ")), nameColumn+2)
			}
			if profile.hues {
				link := v3StyleAt(t, formattingRow(t, h, target), target)
				chatEqual(t, "link underlined", link.Underline != 0, true)
				v3ColorEqual(t, "link has the operator's blue", link.Fg, color.RGBA{R: 0x87, G: 0xaf, B: 0xd7, A: 0xff})
			}
			v2FrameFits(t, h, 80, 34)
		})
	}
}

func TestChatSenderNamesRetiresOutOfPickerNumbers(t *testing.T) {
	h := v3DisplayHarness(t, false)
	h.input(chatKey(tea.KeyF1, 0))
	view := ansi.Strip(h.m.View().Content)
	v3Contains(t, view, "Ctrl+G go to")
	for _, retired := range []string{"/jump", "Alt+N"} {
		chatEqual(t, "help omits "+retired, strings.Contains(view, retired), false)
	}
	h.input(chatKey(tea.KeyEscape, 0))
	h.input(chatKey('k', tea.ModCtrl))
	v2Type(h, "ju")
	chatEqual(t, "no jump completion", strings.Contains(ansi.Strip(h.m.View().Content), "open nav item"), false)
	h.input(chatKey(tea.KeyEscape, 0))
	v2Type(h, "£")
	chatEqual(t, "Option-generated text survives", h.m.State().Draft, "£")
	chatEqual(t, "no obsolete Option tip", strings.Contains(h.m.State().Status, "/jump"), false)
	h.input(chatKey('g', tea.ModCtrl))
	number := canvasJumpNumber(t, ansi.Strip(h.m.View().Content), "claude-1")
	v2Type(h, strconv.Itoa(number))
	h.input(chatKey(tea.KeyEnter, 0))
	chatEqual(t, "numeric Go to opens the agent", h.m.State().Selected, "claude-1")
	h.input(chatKey(rune('0'+number-1), tea.ModAlt))
	chatEqual(t, "Alt+digit leaves selection in place", h.m.State().Selected, "claude-1")
}
