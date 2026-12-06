package main

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"github.com/pairtask/pairtask/internal/chat"
)

// chatSpaceAction runs a space tab's command (#500) exactly as `pairtask
// space VERB --space ID` does on the chat's socket: the same signing with
// this person's keys, the same refusals and wording. Its output goes back
// to the chat only, never to stdout or a log: an invite link is in it.
func chatSpaceAction(cfg chatConfig) chat.SpaceAction {
	return func(ctx context.Context, req chat.SpaceActionRequest) (string, error) {
		var out, errOut bytes.Buffer
		if code := runOperatorPairbook(ctx, spaceActionArgs(cfg, req), &out, &errOut); code != 0 {
			return "", errors.New(lastLine(errOut.String(), "space "+req.Verb+": "))
		}
		return strings.TrimSpace(out.String()), nil
	}
}

// spaceActionArgs is the command line `pairtask space` would be given.
func spaceActionArgs(cfg chatConfig, req chat.SpaceActionRequest) []string {
	args := append([]string{req.Verb}, req.Words...)
	args = append(args, "--space", req.Space, "--socket", cfg.socket, "--timeout", cfg.timeout.String())
	if req.Confirm {
		args = append(args, "--yes")
	}
	return args
}

// lastLine is a failed command's error: its last line, without the
// "space VERB: " prefix. Progress lines before it are dropped.
func lastLine(text, prefix string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if last := strings.TrimPrefix(strings.TrimSpace(lines[len(lines)-1]), prefix); last != "" {
		return last
	}
	return "the command failed without saying why"
}
