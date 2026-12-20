package chat_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

func releaseChat(t *testing.T, notes chat.ReleaseNotes) *chatHarness {
	t.Helper()
	h := newChatHarnessWith(t, chat.DefaultBounds(), protocol.SessionCapabilities, func(o *chat.Options) {
		o.Release = notes
	})
	h.input(tea.WindowSizeMsg{Width: 105, Height: 25})
	inbox, history := h.baseline()
	h.reply(inbox, chatInbox())
	h.reply(history, chatHistory())
	h.await(func() bool { return h.m.State().InFlight == 0 })
	return h
}

func TestWhatsNewAppearsOnceThenVersionReopensIt(t *testing.T) {
	opens := 0
	notes := chat.ReleaseNotes{Version: "v2001.2", Lines: []string{"See file names.", "Use the new shortcut.", "Keep your draft."},
		Opened: func() bool { opens++; return opens == 1 }}
	first := releaseChat(t, notes)
	view := func(h *chatHarness) string { return ansi.Strip(h.m.View().Content) }
	for _, word := range []string{"What’s new in Pairtask v2001.2", "See file names.", "Keep your draft.", "Esc"} {
		v3Contains(t, view(first), word)
	}
	v2Type(first, "hello")
	chatEqual(t, "typing dismissed the recap", strings.Contains(view(first), "See file names."), false)
	chatEqual(t, "first keystroke retained", first.m.State().Draft, "hello")
	second := releaseChat(t, notes)
	if strings.Contains(view(second), "See file names.") {
		t.Fatal("the recap appeared on a repeat open")
	}
	v2Type(second, "my unsent text")
	v2Command(second, "/version")
	v3Contains(t, view(second), "What’s new in Pairtask v2001.2")
	v3Contains(t, view(second), "See file names.")
	second.input(chatKey(tea.KeyEscape, 0))
	chatEqual(t, "Esc closed /version", strings.Contains(view(second), "See file names."), false)
	chatEqual(t, "closing /version kept the draft", second.m.State().Draft, "my unsent text")
	chatEqual(t, "one marker per session", opens, 2)
	for _, request := range second.requests {
		if request.Type == protocol.TypeOperatorSend {
			t.Fatal("reading local release notes sent a message")
		}
	}
}

func TestWhatsNewWithoutNotesStillRecordsTheLaunch(t *testing.T) {
	recorded := false
	h := releaseChat(t, chat.ReleaseNotes{Version: "v2002", Opened: func() bool { recorded = true; return true }})
	v2Command(h, "/version")
	frame := ansi.Strip(h.m.View().Content)
	if strings.Contains(frame, "What’s new") || !recorded {
		t.Fatalf("a missing summary got a panel or lost its baseline\n%s", frame)
	}
	v3Contains(t, frame, "version:")
}

func TestWhatsNewWaitsForAVisiblePanelOnTheFirstSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name          string
		before, after tea.Msg
		help          bool
	}{
		{"help", chatKey(tea.KeyF1, 0), chatKey(tea.KeyEscape, 0), true},
		{"draft", tea.KeyPressMsg{Code: 'a', Text: "a"}, chatKey(tea.KeyBackspace, 0), false},
		{"command", chatKey('k', tea.ModCtrl), chatKey(tea.KeyEscape, 0), false},
		{"tiny terminal", tea.WindowSizeMsg{Width: 15, Height: 3}, tea.WindowSizeMsg{Width: 80, Height: 24}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opens := 0
			h := newChatHarnessWith(t, chat.DefaultBounds(), protocol.SessionCapabilities, func(o *chat.Options) {
				o.Release = chat.ReleaseNotes{Version: "v2004", Lines: []string{"First.", "Second.", "Third."},
					Opened: func() bool { opens++; return true }}
			})
			h.input(tea.WindowSizeMsg{Width: 80, Height: 24})
			h.input(tc.before)
			chatEqual(t, "help before connection", h.m.State().Help, tc.help)
			inbox, history := h.baseline()
			h.reply(inbox, chatInbox())
			h.reply(history, chatHistory())
			h.await(func() bool { return h.m.State().InFlight == 0 })
			chatEqual(t, "help unaffected", h.m.State().Help, tc.help)
			chatEqual(t, "hidden notes are not recorded", opens, 0)
			h.input(tc.after)
			v3Contains(t, ansi.Strip(h.m.View().Content), "What’s new in Pairtask v2004")
			h.input(chatKey(tea.KeyEscape, 0))
			h.input(tea.WindowSizeMsg{Width: 85, Height: 24})
			chatEqual(t, "only one automatic opening", opens, 1)
			chatEqual(t, "summary stays closed", strings.Contains(ansi.Strip(h.m.View().Content), "What’s new"), false)
		})
	}
}

func TestWhatsNewNeverConsumesACommandOrPaste(t *testing.T) {
	notes := chat.ReleaseNotes{Version: "v2003", Lines: []string{"One.", "Two.", "Three."},
		Opened: func() bool { return true }}
	h := releaseChat(t, notes)
	h.input(tea.PasteMsg{Content: "pasted text"})
	chatEqual(t, "paste retained", h.m.State().Draft, "pasted text")
	if strings.Contains(ansi.Strip(h.m.View().Content), "What’s new") {
		t.Fatal("paste left the summary in the way")
	}
	fresh := releaseChat(t, notes)
	v2Type(fresh, "/version")
	fresh.input(chatKey(tea.KeyEnter, 0))
	v3Contains(t, ansi.Strip(fresh.m.View().Content), "What’s new in Pairtask v2003")
}
