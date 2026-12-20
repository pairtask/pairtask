package chat_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func linkTerminal(t *testing.T) {
	t.Helper()
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("TERM_PROGRAM", "iTerm.app")
	t.Setenv("NO_COLOR", "")
	t.Setenv("PAIRTASK_CHAT_OSC8", "")
}

func linkChat(t *testing.T, text string, width int) *chatHarness {
	t.Helper()
	linkTerminal(t)
	h := formattingHarness(t, text, width, 35)
	h.input(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	return h
}

func TestChatLinkVisibleDestination(t *testing.T) {
	const target = "https://actual.test/a_(b)?x=1&y=two#log"
	for _, row := range []struct{ input, visible, url string }{
		{"[other.test](" + target + ")", "other.test <" + target + ">", target},
		{"<http://host.test:8080/a>", "<http://host.test:8080/a>", "http://host.test:8080/a"},
		{"See " + target + ".", "See " + target + ".", target},
		{"[team](mailto:team@example.test)", "team <mailto:team@example.test>", "mailto:team@example.test"},
		{"URL (https://host.test/q).", "URL (https://host.test/q).", "https://host.test/q"},
		{"https://host.test/a_b_c", "https://host.test/a_b_c", "https://host.test/a_b_c"},
		{"**[build](https://host.test/p)**", "build <https://host.test/p>", "https://host.test/p"},
		{"<https://host.test/q?>", "<https://host.test/q?>", "https://host.test/q?"},
		{"'https://host.test/a'", "'https://host.test/a'", "https://host.test/a"},
	} {
		t.Run(row.input, func(t *testing.T) {
			h := linkChat(t, row.input, 140)
			line := formattingRow(t, h, row.url)
			chatEqual(t, "readable destination", strings.TrimSpace(ansi.Strip(line)), row.visible)
			chatEqual(t, "one URL", strings.Count(line, ansi.SetHyperlink(row.url)), 1)
			chatEqual(t, "one end", strings.Count(line, ansi.ResetHyperlink()), 1)
			chatEqual(t, "URL distinct", v3StyleAt(t, line, row.url).Underline != 0, true)
		})
	}
}

func TestChatLinkOnlyAddressCellsCarryDestination(t *testing.T) {
	const target = "https://actual.test/report?key=one&view=two"
	h := linkChat(t, "[other.test]("+target+") then stop", 125)
	check := func(selecting bool) {
		t.Helper()
		row := formattingRow(t, h, target)
		plain := ansi.Strip(row)
		screen := v3StyledRow(row)
		start := strings.Index(plain, target)
		for x := range len(plain) {
			want := ""
			if x >= start && x < start+len(target) {
				want = target
			}
			if selecting && x == strings.Index(plain, "report") {
				want = ""
			}
			chatEqual(t, "destination at "+plain[x:x+1], screen.CellAt(x, 0).Link.URL, want)
		}
	}
	check(false)
	x, y := navTextCell(t, h, "report")
	h.input(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	h.input(tea.MouseMotionMsg{X: x + 1, Y: y, Button: tea.MouseLeft})
	check(true)
	cmd := h.update(tea.MouseReleaseMsg{X: x + 1, Y: y, Button: tea.MouseLeft})
	chatEqual(t, "selection excludes terminal markup", readSelectionClipboard(t, cmd), "r")
}

func TestChatLinkTerminalSeparatorFallsBackToText(t *testing.T) {
	const target = "https://host.test/reports;v=2"
	h := linkChat(t, "[report]("+target+")", 112)
	line := formattingRow(t, h, "report <"+target+">")
	chatEqual(t, "no broken terminal links", strings.Contains(line, "\x1b]8;"), false)
	chatEqual(t, "no misleading underline", v3StyleAt(t, line, target).Underline != 0, false)
}

func TestChatLinkRemainsLiteralInsideCodeAndImages(t *testing.T) {
	const link = "[docs](https://example.test/guide)"
	for _, text := range []string{"`" + link + "`", "```\n" + link + "\n```", "!" + link, "**`" + link + "`**"} {
		h := linkChat(t, text, 122)
		line := formattingRow(t, h, link)
		chatEqual(t, "literal", strings.Contains(line, "\x1b]8;"), false)
	}
}

func TestChatLinkRejectsUnsafeTargets(t *testing.T) {
	for _, target := range []string{
		"file:///tmp/readme", "javascript:void(0)", "https://", "https://good.test@other.test/",
		"https://host.test/\x1b]8;;https://other.test/\a", "https://host.test/\x9c",
		"https://host.test/\u202eabc", "https://host.test/%00", "https://host.test/\\other",
		"mailto:person@example.test%0A", "not-a-url", "https://host.test/%ff", "https://host.test/%1B",
	} {
		t.Run(target, func(t *testing.T) {
			h := linkChat(t, "[label]("+target+")", 140)
			view := h.m.View().Content
			chatEqual(t, "no terminal links", strings.Contains(view, "\x1b]8;"), false)
			chatEqual(t, "markers retained", strings.Contains(ansi.Strip(view), "[label]("), true)
		})
	}
}

func TestChatLinkRejectedMarkupStaysLiteralAsAWhole(t *testing.T) {
	for _, invalid := range []string{
		"[https://label.test](file:///tmp/report)",
		"[label](javascript:show(https://host.test/doc))",
		"[**keep**](not a https://host.test/doc)",
		"![https://label.test](https://host.test/doc)",
	} {
		h := linkChat(t, invalid+" then https://valid.test/", 135)
		line := formattingRow(t, h, "then https://valid.test/")
		chatEqual(t, "literal rejected markup", strings.TrimSpace(ansi.Strip(line)), invalid+" then https://valid.test/")
		chatEqual(t, "only the following address is linked", strings.Count(line, ansi.ResetHyperlink()), 1)
		chatEqual(t, "following address works", strings.Contains(line, ansi.SetHyperlink("https://valid.test/")), true)
	}
}

func TestChatLinkFallbackAndProfileChanges(t *testing.T) {
	const target = "https://host.test/pairtask"
	h := linkChat(t, "[project]("+target+")", 100)
	for _, stage := range []struct {
		profile       colorprofile.Profile
		noColor, term string
		enabled       bool
	}{
		{colorprofile.TrueColor, "", "xterm-256color", true},
		{colorprofile.ASCII, "", "xterm-256color", false},
		{colorprofile.NoTTY, "", "xterm-256color", false},
		{colorprofile.TrueColor, "1", "xterm-256color", false},
		{colorprofile.TrueColor, "", "dumb", false},
		{colorprofile.TrueColor, "", "xterm-256color", true},
	} {
		t.Setenv("NO_COLOR", stage.noColor)
		t.Setenv("TERM", stage.term)
		h.input(tea.ColorProfileMsg{Profile: stage.profile})
		line := formattingRow(t, h, target)
		chatEqual(t, "profile changes leave the URL visible", strings.TrimSpace(ansi.Strip(line)), "project <"+target+">")
		chatEqual(t, "profile changes update cached body", strings.Contains(line, ansi.SetHyperlink(target)), stage.enabled)
	}
}

func TestChatLinkWrapAndCopy(t *testing.T) {
	const short = "https://example.test/one-two"
	h := linkChat(t, "Read at "+short, 35)
	line := formattingRow(t, h, short)
	chatEqual(t, "keep a fitting URL together", strings.TrimSpace(ansi.Strip(line)), short)
	long := "https://example.test/" + strings.Repeat("a_b-c", 24) + "Z"
	h = linkChat(t, "[release]("+long+")", 38)
	n := 0
	for _, row := range strings.Split(h.m.View().Content, "\n") {
		opens := strings.Count(row, ansi.SetHyperlink(long))
		n += opens
		chatEqual(t, "every row ends its own link", strings.Count(row, ansi.ResetHyperlink()), opens)
	}
	if n < 2 {
		t.Fatalf("wrapped URL had %d clickable parts", n)
	}
	chatEqual(t, "selection contains just the URL", copyAcrossWrappedRows(t, h, "https:", "Z"), long)
}

func TestChatLinkFindAndRawCopy(t *testing.T) {
	const text = "See [issue](https://example.test/42)"
	h := linkChat(t, text, 108)
	for _, query := range []string{"issue <https://example.test/42>", "[issue](https://example.test/42)"} {
		v2Command(h, "/find "+query)
		chatEqual(t, "find "+query, strings.Contains(h.m.State().Status, "found #7"), true)
	}
	h.input(chatKey('k', tea.ModCtrl))
	v2Type(h, "copy #7")
	cmd := h.update(chatKey(tea.KeyEnter, 0))
	if cmd == nil {
		t.Fatal("copy returned no clipboard command")
	}
	chatEqual(t, "raw markup", cmd(), tea.SetClipboard(text)())
}

func TestChatLinkInTable(t *testing.T) {
	h := linkChat(t, "| Name | More |\n| --- | --- |\n| A | [issue](https://host.test/1) |", 125)
	line := formattingRow(t, h, "https://host.test/1")
	chatEqual(t, "visible table target", strings.Contains(ansi.Strip(line), "issue <https://host.test/1>"), true)
	chatEqual(t, "linked table target", strings.Contains(line, ansi.SetHyperlink("https://host.test/1")), true)
}

func TestChatLinkPlainOnUnknownTerminal(t *testing.T) {
	linkTerminal(t)
	for _, name := range []string{"TERM_PROGRAM", "VTE_VERSION", "WT_SESSION"} {
		t.Setenv(name, "")
	}
	h := formattingHarness(t, "[file](https://host.test/p)", 100, 25)
	h.input(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	line := formattingRow(t, h, "https://host.test/p")
	chatEqual(t, "unknown terminal", strings.Contains(line, "\x1b]8;"), false)
	chatEqual(t, "visible fallback", strings.TrimSpace(ansi.Strip(line)), "file <https://host.test/p>")
}

func TestChatLinkHostHintInSecuredChat(t *testing.T) {
	const target = "https://host.test/doc"
	linkTerminal(t)
	for _, name := range []string{"TERM_PROGRAM", "VTE_VERSION", "WT_SESSION"} {
		t.Setenv(name, "")
	}
	h := formattingHarness(t, target, 98, 25)
	for _, row := range []struct {
		hint, noColor string
		want          bool
	}{
		{"1", "", true},
		{"1", "1", false},
		{"unknown", "", false},
	} {
		t.Setenv("PAIRTASK_CHAT_OSC8", row.hint)
		t.Setenv("NO_COLOR", row.noColor)
		h.input(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
		line := formattingRow(t, h, target)
		chatEqual(t, "launcher hint", strings.Contains(line, ansi.SetHyperlink(target)), row.want)
	}
}

func TestChatLinkPairedTabHonorsProfileChanges(t *testing.T) {
	linkTerminal(t)
	h, c := pauseChatHarness(t, false, true)
	h.input(tea.WindowSizeMsg{Width: 105, Height: 32})
	h.input(chatKey(tea.KeyEscape, 0))
	h.input(chatKey(tea.KeyTab, 0))
	req := h.take(protocol.TypeOperatorContact)
	row := protocol.ContactMessageView{ID: "link", Cursor: 1, PairingEpoch: c.PairingEpoch,
		Direction: "in", Text: "[report](https://host.test/r)"}
	h.reply(req, contactMessagesPage(c.IdentityKey, row))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ASCII, colorprofile.TrueColor} {
		h.input(tea.ColorProfileMsg{Profile: profile})
		line := formattingRow(t, h, "https://host.test/r")
		chatEqual(t, "paired target", strings.Contains(ansi.Strip(line), "report <https://host.test/r>"), true)
		chatEqual(t, "paired hyperlink mode", strings.Contains(line, ansi.SetHyperlink("https://host.test/r")), profile == colorprofile.TrueColor)
	}
}

func TestChatLinkLargeTargetsStayVisibleWithoutRepeatingTheURLOnEachRow(t *testing.T) {
	for _, size := range []int{1200, 2400} {
		target := "https://host.test/" + strings.Repeat("x", size) + "Z"
		h := linkChat(t, "[ticket]("+target+")", 32)
		h.input(tea.WindowSizeMsg{Width: 32, Height: 114})
		view := h.m.View().Content
		chatEqual(t, "bounded output", strings.Contains(view, "\x1b]8;"), false)
		chatEqual(t, "large URL survives copy", copyAcrossWrappedRows(t, h, "https:", "Z"), target)
	}
}
