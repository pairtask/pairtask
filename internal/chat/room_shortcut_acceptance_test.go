package chat_test

import (
	"strings"
	"testing"
)

// Tell the operator where to go next, without losing the answer or
// applying an unrelated shortcut's warning to an outstanding action.
func TestRoomShortcutNoteBelongsToTheActionThatRan(t *testing.T) {
	f := newFakeSpaces(map[string]spaceAnswer{"groups": {text: "Design hosts #studio"}})
	f.hold = make(chan struct{})
	h := spaceActionHarness(t, f)
	v2Command(h, "/groups")
	chatEqual(t, "first action", f.next(t).Verb, "groups")
	v2Command(h, "/host design studio")
	close(f.hold)
	shows(h, "Design hosts #studio")
	f.none(t)
	view := screen(h)
	if !strings.Contains(view, "/groupsisdeprecated") || !strings.Contains(view, "/rooms") || strings.Contains(view, "/hostisdeprecated") {
		t.Fatalf("wrong shortcut guidance: %s", view)
	}
}
