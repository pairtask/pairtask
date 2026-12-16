package chat

import (
	"slices"
	"testing"
)

func TestHostedNeverPostsPrivateDraft(t *testing.T) {
	m := hostedModel()
	m.openNamed("studio@home")
	m.compose.editor.SetValue("@")
	m.afterEdit()
	if m.compose.picker == nil || !slices.Contains(m.mentionCandidates(""), pickPrivate) {
		return
	}
	m.complete(pickPrivate)
	m.compose.editor.SetValue("only for the person")
	m.afterEdit()
	m.enter()
	if op := m.contacts.send; op != nil && op.msg.Room != "" {
		t.Fatalf("private selection sent room post to %q", op.msg.Room)
	}
}
