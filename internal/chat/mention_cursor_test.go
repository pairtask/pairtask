package chat

import (
	"strings"
	"testing"
)

func TestMentionCursorPrivateModeKeepsTheParkedDraftIntact(t *testing.T) {
	m := sharedReviewModel()
	m.compose.editor.SetValue("before @op after")
	m.compose.editor.SetCursorColumn(len("before @op"))
	m.afterEdit()
	if p := m.compose.openPicker(PickerAgent); p == nil || p.items[0] != pickPrivate {
		t.Fatal("no private choice at the cursor")
	}
	m.complete(pickPrivate)
	expectDraft(t, m, true, "")
	m.compose.editor.SetValue("only us")
	m.afterEdit()
	m.escape()
	expectDraft(t, m, false, "before  after")
}

func TestMentionCursorAcrossSoftWraps(t *testing.T) {
	c := newComposer()
	c.setWidth(24)
	prefix := strings.Repeat("word ", 10) + "世界 "
	suffix := " later\n" + strings.Repeat("tail ", 15)
	c.editor.SetValue("first\n" + prefix + "@cl" + suffix)
	c.editor.CursorStart()
	c.editor.CursorUp()
	c.editor.SetCursorColumn(len([]rune(prefix + "@cl")))
	edit, ok := c.mentionAtCursor()
	if !ok || edit.fragment != "cl" {
		t.Fatal("no fragment on a wrapped line")
	}
	c.replaceMention(edit, "@claude")
	c.editor.InsertString("!")
	if got := c.editor.Value(); got != "first\n"+prefix+"@claude!"+suffix {
		t.Fatalf("misplaced cursor or changed text: %q", got)
	}
}
