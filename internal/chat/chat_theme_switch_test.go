package chat_test

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// The palette follows the terminal's reported background (the chat
// design, §1), and a switch redraws everything already drawn: no row keeps
// the other palette's colours.
func TestChatThemeSwitchRedrawsEveryRow(t *testing.T) {
	row := designContactRow()
	row.Text = "THEMESWITCH with `code` and **bold**"
	h := designRoom(t, designRoomInbound(row), designSent(61710, "THEMESWITCH sent"))
	dark := []string{"154;159;164", "42;44;47", "135;175;215"}    // muted, code, you
	light := []string{"100;105;111", "241;241;238", "47;102;144"} // muted, code, you
	assertPalette := func(want, not []string) {
		t.Helper()
		frame := h.m.View().Content
		for _, rgb := range not {
			if strings.Contains(frame, rgb) {
				t.Fatalf("frame keeps the other palette's %s", rgb)
			}
		}
		found := false
		for _, rgb := range want {
			found = found || strings.Contains(frame, rgb)
		}
		if !found {
			t.Fatal("frame shows none of the palette's colours")
		}
	}
	assertPalette(dark, light)
	h.input(tea.BackgroundColorMsg{Color: color.White})
	assertPalette(light, dark)
	h.input(chatKey(tea.KeyTab, 0)) // the conversation opened before keeps its own draft; it takes the new palette too
	assertPalette(light, dark)
	h.input(tea.BackgroundColorMsg{Color: color.Black})
	assertPalette(dark, light)
	if h.m.State().InFlight != 0 {
		t.Error("a palette switch sent a request")
	}
}
