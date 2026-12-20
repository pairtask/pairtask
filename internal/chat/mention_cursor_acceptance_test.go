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

func TestMentionCursorTabWithinNameReplacesTheWholeName(t *testing.T) {
	for _, marked := range []string{
		"@cl|aude-1 please",
		"ask @cl|aude-1, please",
		"世界\nask @cl|au!\nnext",
	} {
		t.Run(marked, func(t *testing.T) {
			h := mentionDraft(t, "claude-1")
			insertMention(h, marked, "")
			h.input(chatKey(tea.KeyTab, 0))
			v2Type(h, "?")
			want := strings.NewReplacer("@cl|aude-1", "@claude-1?", "@cl|au", "@claude-1?").Replace(marked)
			chatEqual(t, "name replaced once, cursor after it", h.m.State().Draft, want)
			chatEqual(t, "Tab never sends", h.m.State().InFlight, 0)
		})
	}
}

func TestMentionCursorInsidePairedNameKeepsScope(t *testing.T) {
	h, _ := pairedMentionsChat(t, true)
	insertMention(h, "ask @remote-a@Of|fice later", "")
	v2PickAgent(h, "remote-a@Office")
	chatEqual(t, "single qualified name", h.m.State().Draft, "ask @remote-a@Office later")
}

func TestMentionCursorEnterAfterCompleteNameSendsOnce(t *testing.T) {
	for _, marked := range []string{
		"ask @claude-1| about it",
		"@claude-1| please",
		"ask @claude-1|, please",
		"first\n@claude-1|\nlast",
	} {
		t.Run(marked, func(t *testing.T) {
			h := mentionDraft(t, "claude-1")
			insertMention(h, marked, "")
			sent := v2Send(h)
			chatEqual(t, "draft sent intact", v2Body(t, sent), strings.Replace(marked, "|", "", 1))
			chatEqual(t, "only a leading tag addresses", slices.Contains(sent.Mentions, "claude-1"), strings.HasPrefix(marked, "@"))
		})
	}
}

func TestMentionCursorMixedPasteStaysLiteralWhenMovingBack(t *testing.T) {
	for _, name := range []string{"@claude-1", "@cl"} {
		t.Run(name, func(t *testing.T) {
			h := mentionDraft(t, "claude-1")
			v2Type(h, "ask ")
			h.input(tea.PasteMsg{Content: name + " about it"})
			for range " about it" {
				h.input(chatKey(tea.KeyLeft, 0))
			}
			sent := v2Send(h)
			chatEqual(t, "mixed paste stays literal", v2Body(t, sent), "ask "+name+" about it")
			chatEqual(t, "body remains unaddressed", len(sent.Mentions), 0)
		})
	}
}

func TestMentionCursorSeparatesPastedAndTypedCopies(t *testing.T) {
	h := mentionDraft(t, "claude-1")
	insertMention(h, "世界 |@cl later", "")
	h.input(tea.PasteMsg{Content: "@cl "})
	h.input(chatKey(tea.KeyLeft, 0))
	if h.m.State().Picker != nil {
		t.Fatal("a pasted copy opened the picker")
	}
	for range " @cl" {
		h.input(chatKey(tea.KeyRight, 0))
	}
	v2PickAgent(h, "claude-1")
	chatEqual(t, "typed copy still completes", h.m.State().Draft, "世界 @cl @claude-1 later")
}

func TestMentionCursorTypedPickBeforeMixedPasteKeepsLiteralMark(t *testing.T) {
	h := mentionDraft(t, "claude-1")
	v2Type(h, " ask ")
	h.input(tea.PasteMsg{Content: "@cl later"})
	h.input(chatKey(tea.KeyHome, 0))
	v2Type(h, "@cl")
	v2PickAgent(h, "claude-1")
	h.input(chatKey(tea.KeyEnd, 0))
	for range " later" {
		h.input(chatKey(tea.KeyLeft, 0))
	}
	sent := v2Send(h)
	chatEqual(t, "typed tag and pasted text", v2Body(t, sent), "@claude-1 ask @cl later")
	chatEqual(t, "typed tag still addresses", strings.Join(sent.Mentions, ","), "claude-1")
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
