package chat_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func TestPagingWithoutFnMatchesPageKeys(t *testing.T) {
	h := mouseHarness(t)
	h.input(chatKey(tea.KeyPgUp, 0))
	step := h.m.State().ScrollOffset
	if step == 0 {
		t.Fatal("the transcript must be longer than one page")
	}
	h.input(chatKey(tea.KeyEnd, tea.ModCtrl))
	h.input(chatKey(tea.KeyUp, tea.ModShift))
	chatEqual(t, "Shift+Up goes back one page", h.m.State().ScrollOffset, step)
	h.input(chatKey(tea.KeyDown, tea.ModShift))
	chatEqual(t, "Shift+Down returns to newest", h.m.State().ScrollOffset, 0)
	chatEqual(t, "neither shortcut sends", h.m.State().Intent, nil)
}

func TestPagingWithoutFnIgnoresLockStates(t *testing.T) {
	h := mouseHarness(t)
	h.input(chatKey(tea.KeyPgUp, 0))
	step := h.m.State().ScrollOffset
	h.input(chatKey(tea.KeyEnd, tea.ModCtrl))
	// Kitty encodes Caps Lock and Num Lock alongside Shift.
	for seq, locks := range map[string]tea.KeyMod{
		"\x1b[1;66A":  tea.ModCapsLock,
		"\x1b[1;130A": tea.ModNumLock,
		"\x1b[1;194A": tea.ModCapsLock | tea.ModNumLock,
	} {
		var decoder uv.EventDecoder
		n, event := decoder.Decode([]byte(seq))
		up, ok := event.(uv.KeyPressEvent)
		if !ok || n != len(seq) {
			t.Fatalf("could not decode %q: %#v", seq, event)
		}
		chatEqual(t, "decoded arrow", up.Code, rune(tea.KeyUp))
		chatEqual(t, "decoded lock states", up.Mod, tea.ModShift|locks)
		h.input(tea.KeyPressMsg(up))
		chatEqual(t, "locked Shift+Up pages", h.m.State().ScrollOffset, step)
		h.input(chatKey(tea.KeyDown, tea.ModShift|tea.ModScrollLock))
		chatEqual(t, "Scroll Lock leaves Shift+Down available", h.m.State().ScrollOffset, 0)
	}
	for _, extra := range []tea.KeyMod{tea.ModCtrl, tea.ModAlt, tea.ModSuper, tea.ModMeta} {
		h.input(chatKey(tea.KeyUp, tea.ModShift|tea.ModNumLock|extra))
		chatEqual(t, "additional modifiers do not page", h.m.State().ScrollOffset, 0)
	}
	chatEqual(t, "no outgoing send", h.m.State().Intent, nil)
}

func TestPagingWithoutFnHelpIsLocalToPanel(t *testing.T) {
	h := mouseHarness(t)
	v2Type(h, "keep my draft")
	h.input(chatKey(tea.KeyF1, 0))
	first := ansi.Strip(h.m.View().Content)
	h.input(chatKey(tea.KeyDown, tea.ModShift))
	if first == ansi.Strip(h.m.View().Content) {
		t.Fatal("Shift+Down did not page through help")
	}
	h.input(chatKey(tea.KeyUp, tea.ModShift))
	chatEqual(t, "first help page restored", ansi.Strip(h.m.View().Content), first)
	for _, hint := range []string{"Shift+↑", "Shift+↓", "/bottom", "everyone there sees"} {
		if !strings.Contains(first, hint) {
			t.Errorf("missing help for %s", hint)
		}
	}
	chatEqual(t, "transcript stayed put", h.m.State().ScrollOffset, 0)
	chatEqual(t, "draft survived", h.m.State().Draft, "keep my draft")
}

func TestPagingWithoutFnDoesNotStealMultilineSelection(t *testing.T) {
	for _, mod := range []tea.KeyMod{tea.ModShift, tea.ModShift | tea.ModCapsLock | tea.ModNumLock} {
		h := mouseHarness(t)
		v2Type(h, "first\nsecond")
		h.input(chatKey(tea.KeyUp, mod))
		chatEqual(t, "draft key did not scroll transcript", h.m.State().ScrollOffset, 0)
		v2Type(h, "!")
		chatEqual(t, "typing replaced the selection", h.m.State().Draft, "first!")
	}
}

func TestPagingWithoutFnBottomKeepsDraftAndHistory(t *testing.T) {
	h := mouseHarness(t)
	v2Type(h, "keep these words")
	h.input(chatKey(tea.KeyPgUp, 0))
	before := h.m.State()
	v2Command(h, "/bottom")
	chatEqual(t, "back to newest", h.m.State().ScrollOffset, 0)
	chatEqual(t, "bottom does not submit", h.m.State().Intent, nil)
	chatEqual(t, "draft survived", h.m.State().Draft, before.Draft)
	chatEqual(t, "history survived", len(h.m.State().Entries), len(before.Entries))
	chatEqual(t, "command closed", h.m.State().CommandLine, nil)
	if !strings.Contains(ansi.Strip(h.m.View().Content), "body wheel-24") {
		t.Fatal("latest message not visible")
	}
}

func TestPagingWithoutFnFromTheCommandLine(t *testing.T) {
	h := mouseHarness(t)
	v2Type(h, "editing this")
	h.input(chatKey('k', tea.ModCtrl))
	h.input(chatKey(tea.KeyUp, tea.ModShift))
	if h.m.State().ScrollOffset == 0 {
		t.Fatal("command line did not allow paging with a parked draft")
	}
	h.input(chatKey(tea.KeyDown, tea.ModShift))
	chatEqual(t, "back down", h.m.State().ScrollOffset, 0)
	chatEqual(t, "parked draft", h.m.State().Draft, "editing this")
}

func TestPagingWithoutFnStaysInsidePreview(t *testing.T) {
	h := consentInputHarness(t)
	v2Type(h, "untouched")
	before := h.m.State()
	page := consentInputPage()
	page.ConsentPage.Items[0].Text = consentFixtureText + strings.Repeat("\nread this", 80) + "\nEND OF PREVIEW"
	consentInputOpen(t, h, page)
	atEnd := func() bool { return strings.Contains(ansi.Strip(h.m.View().Content), "END OF PREVIEW") }
	chatEqual(t, "preview starts above the end", atEnd(), false)
	for range 8 {
		h.input(chatKey(tea.KeyDown, tea.ModShift))
	}
	chatEqual(t, "preview can reach the end", atEnd(), true)
	h.input(chatKey(tea.KeyUp, tea.ModShift))
	chatEqual(t, "can page back", atEnd(), false)
	consentInputNoWrites(t, h)
	consentAssertScrollState(t, before, h.m.State())
}
