package chat_test

import (
	"image/color"
	"strings"
	"testing"
)

// A terminal without OSC 8 gets no hyperlink, and the address still looks
// like the link it is: the blue of "you", underlined (the chat design of
// 2026-12-23, §3).
func TestChatLinkLooksLikeALinkWithoutTerminalHyperlinks(t *testing.T) {
	const target = "https://example.test/report"
	h := formattingHarness(t, "see <"+target+"> today", 100, 25)
	line := formattingRow(t, h, target)
	chatEqual(t, "no terminal hyperlink", strings.Contains(line, "\x1b]8;"), false)
	style := v3StyleAt(t, line, target)
	chatEqual(t, "address underlined", style.Underline != 0, true)
	v3ColorEqual(t, "address in the blue of you", style.Fg, color.RGBA{R: 0x87, G: 0xaf, B: 0xd7, A: 0xff})
	chatEqual(t, "the words around it stay ink", v3StyleAt(t, line, "today").Fg == nil, true)
}
