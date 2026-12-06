package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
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

// The chat's space command runs the real `pairtask space` code against a
// broker socket: the pin is read, the share goes to the tab's space, and
// the CLI's own answer comes back.
func TestChatShareGoesThroughTheSpaceCommand(t *testing.T) {
	path, seen := pairingCLISocket(t, func(req map[string]any) map[string]any {
		switch decodeSpaceCLI(t, req).Op {
		case protocol.SpaceOpList:
			return spaceCLIResult()
		case protocol.SpaceOpMapShare:
			return map[string]any{"type": protocol.TypeOperatorSpaceResult, "space_result": map[string]any{"shares": []any{"codex-1"}}}
		}
		return map[string]any{"type": protocol.TypeError, "code": protocol.ErrSpace, "detail": "unexpected"}
	})
	action := chatSpaceAction(chatConfig{socket: path, timeout: 5 * time.Second})
	out, err := action(context.Background(), chat.SpaceActionRequest{Verb: "share", Space: commandSpaceID, Words: []string{"codex-1"}})
	if err != nil || !strings.Contains(out, "Listed in "+commandSpaceID+": codex-1") {
		t.Fatalf("share: %q, %v", out, err)
	}
	var share protocol.SpaceRequest
	for len(seen) > 0 {
		if r := decodeSpaceCLI(t, <-seen); r.Op == protocol.SpaceOpMapShare {
			share = r
		}
	}
	if share.Space != commandSpaceID || share.Agent != "codex-1" {
		t.Fatalf("share request: %+v", share)
	}
}

// A refusal from the broker comes back as the command's error, without the
// CLI's "space VERB:" prefix.
func TestChatSpaceCommandRefusalIsItsError(t *testing.T) {
	path, _ := pairingCLISocket(t, func(req map[string]any) map[string]any {
		if decodeSpaceCLI(t, req).Op == protocol.SpaceOpList {
			return spaceCLIResult()
		}
		return map[string]any{"type": protocol.TypeError, "code": protocol.ErrMalformedFrame, "detail": "unknown space op map_share"}
	})
	action := chatSpaceAction(chatConfig{socket: path, timeout: 5 * time.Second})
	_, err := action(context.Background(), chat.SpaceActionRequest{Verb: "share", Space: commandSpaceID, Words: []string{"codex-1"}})
	if err == nil || !strings.Contains(err.Error(), "unknown space op map_share") || strings.HasPrefix(err.Error(), "space share:") {
		t.Fatalf("refusal: %v", err)
	}
}
