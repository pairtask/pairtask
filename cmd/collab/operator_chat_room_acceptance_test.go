package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestOperatorChatRoomLinkArguments(t *testing.T) {
	workspace := "sha256:" + strings.Repeat("a", 64)
	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{name: "local room", args: []string{"--room", "support"}, code: -1},
		{name: "paired room", args: []string{"--room", "support", "--workspace", workspace}, code: -1},
		{name: "invalid room", args: []string{"--room", "bad/name"}, code: 2},
		{name: "workspace without room", args: []string{"--workspace", workspace}, code: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var diagnostics bytes.Buffer
			if _, code := parseChat(tc.args, &diagnostics); code != tc.code {
				t.Fatalf("parseChat(%q) returned %d, want %d. %s", tc.args, code, tc.code, diagnostics.String())
			}
		})
	}
}
