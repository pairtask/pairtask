package main

import (
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/chat"
)

// A space tab's command is the CLI's own, for that space, on the chat's
// socket; only a confirmed leave adds --yes.
func TestChatSpaceCommandsAreTheCLIsForTheTabsSpace(t *testing.T) {
	cfg := chatConfig{socket: "/run/op.sock", timeout: 5 * time.Second}
	space := "0123456789abcdef0123456789abcdef"
	for _, tc := range []struct {
		req  chat.SpaceActionRequest
		want string
	}{
		{chat.SpaceActionRequest{Verb: "share", Space: space, Words: []string{"codex-1"}}, "share codex-1 --space " + space + " --socket /run/op.sock --timeout 5s"},
		{chat.SpaceActionRequest{Verb: "leave", Space: space}, "leave --space " + space + " --socket /run/op.sock --timeout 5s"},
		{chat.SpaceActionRequest{Verb: "leave", Space: space, Confirm: true}, "leave --space " + space + " --socket /run/op.sock --timeout 5s --yes"},
	} {
		if got := strings.Join(spaceActionArgs(cfg, tc.req), " "); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.req.Verb, got, tc.want)
		}
	}
}

func TestChatSpaceCommandErrorIsItsLastLine(t *testing.T) {
	if got := lastLine("signing…\nspace leave: you own it\n", "space leave: "); got != "you own it" {
		t.Fatalf("got %q", got)
	}
	if got := lastLine("", "space leave: "); got == "" {
		t.Fatal("an empty failure says nothing")
	}
}
