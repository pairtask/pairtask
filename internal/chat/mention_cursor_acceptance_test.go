package chat_test

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/chat"
)

func mentionDraft(t *testing.T, id string) *chatHarness {
	t.Helper()
	h := newChatHarness(t, chat.Bounds{})
	msg := chatIncoming("known", 1)
	msg.From = id
	v2History(h, msg)
	return h
}

// Type a draft, then edit it where the marker was, using real cursor keys.
func insertMention(h *chatHarness, draft, fragment string) {
	h.t.Helper()
	before, after, ok := strings.Cut(draft, "|")
	if !ok {
		h.t.Fatal("missing cursor marker")
	}
	v2Type(h, before+after)
	for range after {
		h.input(chatKey(tea.KeyLeft, 0))
	}
	v2Type(h, fragment)
}

func TestMentionCursorKeepsBothSidesAndPlacesTheNextKey(t *testing.T) {
	for _, draft := range []string{
		"fix this | please",
		"你好  |  спасибо",
		"first\ncheck | please\nlast",
		"first\n| please",
		"fix this |\nlast",
		"before |, then more",
	} {
		t.Run(draft, func(t *testing.T) {
			h := mentionDraft(t, "claude-1")
			insertMention(h, draft, "@cl")
			v2PickAgent(h, "claude-1")
			chatEqual(t, "only the fragment changed", h.m.State().Draft, strings.Replace(draft, "|", "@claude-1", 1))
			if h.m.State().Picker != nil || h.m.State().Intent != nil {
				t.Fatal("completion reopened the picker or sent the draft")
			}
			v2Type(h, "!")
			chatEqual(t, "cursor follows the pick", h.m.State().Draft, strings.Replace(draft, "|", "@claude-1!", 1))
		})
	}
}

func TestMentionCursorBodyPickDoesNotAddressTheMessage(t *testing.T) {
	h := mentionDraft(t, "claude-1")
	insertMention(h, "fix this | please", "@cl")
	h.input(chatKey(tea.KeyTab, 0))
	chatEqual(t, "Tab inserts the name", h.m.State().Draft, "fix this @claude-1 please")
	sent := v2Send(h)
	chatEqual(t, "audience unchanged", sent.To, "*")
	chatEqual(t, "no assignment", len(sent.Mentions), 0)
	chatEqual(t, "text retained", v2Body(t, sent), "fix this @claude-1 please")
}

func TestMentionCursorPairedNamesKeepTheSuffix(t *testing.T) {
	for _, id := range []string{"remote-a@Office", "home-b@here"} {
		t.Run(id, func(t *testing.T) {
			h, _ := pairedMentionsChat(t, true)
			insertMention(h, "ask | later", "@"+id[:len(id)-2])
			v2PickAgent(h, id)
			chatEqual(t, "paired pick keeps both sides", h.m.State().Draft, "ask @"+id+" later")
			chatEqual(t, "completion sends nothing", h.m.State().InFlight, 0)
		})
	}
}

func TestMentionCursorEditsEarlierTagWithoutOfferingOtherRecipients(t *testing.T) {
	h, _ := pairedMentionsChat(t, true)
	insertMention(h, "| @home-a please", "@")
	p := h.m.State().Picker
	if p == nil {
		t.Fatal("no picker before the other recipient")
	}
	chatEqual(t, "offers the new recipient", slices.Contains(p.Items, "remote-a"), true)
	chatEqual(t, "omits the later recipient", slices.Contains(p.Items, "home-a"), false)
	v2PickAgent(h, "remote-a")
	chatEqual(t, "later tag kept", h.m.State().Draft, "@remote-a @home-a please")
	if strings.Contains(h.m.State().Hint, "editing") {
		t.Fatal("completed recipient is still marked as being edited")
	}
	v3Contains(t, h.m.State().Hint, "remote-a@Office")
	v3Contains(t, h.m.State().Hint, "home-a@Office")
}

func TestMentionCursorLiteralIDCannotDiscardTheSuffix(t *testing.T) {
	h := mentionDraft(t, "a,b")
	insertMention(h, "| keep this", "@")
	v2PickAgent(h, "a,b")
	chatEqual(t, "literal pick refused", h.m.State().Draft, "@ keep this")
	chatEqual(t, "picker cannot send", h.m.State().Intent, nil)
}

func TestMentionCursorIgnoresEmailEscapeAndPaste(t *testing.T) {
	for _, prefix := range []string{"email somebody", "say \\", ""} {
		t.Run(prefix, func(t *testing.T) {
			h := mentionDraft(t, "claude-1")
			if prefix == "" {
				h.input(tea.PasteMsg{Content: "literal @cl"})
				h.input(chatKey(tea.KeyLeft, 0))
			} else {
				insertMention(h, prefix+"| please", "@cl")
			}
			if h.m.State().Picker != nil {
				t.Fatal("literal text opened the picker")
			}
		})
	}
}
