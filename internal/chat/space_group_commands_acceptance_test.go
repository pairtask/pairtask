package chat_test

import (
	"strings"
	"testing"
)

func TestSpaceGroupCommandTargetsSelectedSpace(t *testing.T) {
	for _, line := range []string{"groups", "host design studio", "unhost design", "ask design @alpha @beta", "withdraw design", "admit design 0123abcd @beta", "decline design 0123abcd"} {
		words := strings.Fields(line)
		t.Run(words[0], func(t *testing.T) {
			f := newFakeSpaces(map[string]spaceAnswer{words[0]: {text: "Recorded"}})
			h := spaceActionHarness(t, f)
			v2Command(h, "/"+line)
			req := f.next(t)
			chatEqual(t, "space", req.Space, joinedSpaceID)
			chatEqual(t, "verb", req.Verb, words[0])
			chatEqual(t, "arguments", strings.Join(req.Words, " "), strings.Join(words[1:], " "))
		})
	}
}

func TestSpaceGroupListShowsPendingRequest(t *testing.T) {
	f := newFakeSpaces(map[string]spaceAnswer{"groups": {text: "Design has no room yet.\nEngineering hosts #build here.\n  Ben asks to add @beta. To admit: admit Engineering abcdef123456 @beta"}})
	h := spaceActionHarness(t, f)
	v2Command(h, "/groups")
	shows(h, "abcdef123456")
}
