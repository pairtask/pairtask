package main

import (
	"io"
	"strings"
	"testing"
)

func TestDesktopChatRoomLinkArguments(t *testing.T) {
	workspace := "sha256:" + strings.Repeat("a", 64)
	for _, tc := range []struct {
		name  string
		args  []string
		valid bool
	}{
		{name: "local room", args: []string{"--room", "support"}, valid: true},
		{name: "paired room", args: []string{"--room", "support", "--workspace", workspace}, valid: true},
		{name: "invalid room", args: []string{"--room", "bad/name"}},
		{name: "workspace without room", args: []string{"--workspace", workspace}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseChat(tc.args, io.Discard); (err == nil) != tc.valid {
				t.Fatalf("parseChat(%q) = %v, want valid=%t", tc.args, err, tc.valid)
			}
		})
	}
}
