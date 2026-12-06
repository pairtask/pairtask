package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/spaceowner"
	"github.com/pairtask/pairtask/pairbook"
)

// chatSpaceAction runs a space tab's command (#500) as `pairtask space VERB
// --space ID` does on the chat's socket: the same signing with this
// person's keys, the same refusals and wording. Its output goes back to the
// chat only, never to stdout or a log: an invite link is in it.
//
// Leaving is typed rather than run as the CLI: the preview is the CLI's
// own description with the map it was read from, and leaving sends only
// while the space is still at that map, so it never takes a machine added
// after the preview (codex-1).
func chatSpaceAction(cfg chatConfig) chat.SpaceAction {
	return func(ctx context.Context, req chat.SpaceActionRequest) (chat.SpaceActionResult, error) {
		if req.Verb == "leave" {
			return chatLeave(ctx, chatSpaceSession(cfg), req)
		}
		var out, errOut bytes.Buffer
		if code := runOperatorPairbook(ctx, spaceActionArgs(cfg, req), &out, &errOut); code != 0 {
			return chat.SpaceActionResult{}, errors.New(lastLine(errOut.String(), "space "+req.Verb+": "))
		}
		return chat.SpaceActionResult{Text: strings.TrimSpace(out.String())}, nil
	}
}

func chatSpaceSession(cfg chatConfig) *pairbookSession {
	return &pairbookSession{call: operatorCall{socket: cfg.socket, timeout: cfg.timeout}}
}

// errSpaceChanged: the space's map moved since the preview, so who and which
// machines would leave may differ.
var errSpaceChanged = errors.New("the space changed since the preview; run /leave again to see who would leave")

// chatLeave previews leaving, or leaves at exactly the previewed map.
func chatLeave(ctx context.Context, s *pairbookSession, req chat.SpaceActionRequest) (chat.SpaceActionResult, error) {
	l, cur, err := s.leavingAt(ctx, req.Space)
	if err == nil {
		err = l.mayLeave()
	}
	if err != nil {
		return chat.SpaceActionResult{}, err
	}
	if !req.Confirm {
		return chat.SpaceActionResult{Text: l.leaveText(), Mark: markText(cur.Mark)}, nil
	}
	if markText(cur.Mark) != req.Mark {
		return chat.SpaceActionResult{}, errSpaceChanged
	}
	return chat.SpaceActionResult{Text: "Asked to leave " + l.label() + "; it takes effect when the owner next syncs the space. Direct pairings stay."},
		s.leaveAt(ctx, l.space, cur)
}

// leaveAt sends this person's leave against the map cur, the one previewed.
func (s *pairbookSession) leaveAt(ctx context.Context, space string, cur spaceowner.Current) error {
	me, err := s.person()
	if err != nil {
		return err
	}
	ch := me.Change(spaceowner.Request{Action: pairbook.ChangeLeave, Space: space, Base: cur.Mark}, time.Now())
	return s.send(ctx, protocol.SpaceRequest{Op: protocol.SpaceOpMapSubmit, Space: space}, ch)
}

// markText names a map: its version and digest.
func markText(m pairbook.Mark) string { return fmt.Sprintf("%d:%x", m.Version, m.Digest) }

// spaceActionArgs is the command line `pairtask space` would be given.
func spaceActionArgs(cfg chatConfig, req chat.SpaceActionRequest) []string {
	args := append([]string{req.Verb}, req.Words...)
	return append(args, "--space", req.Space, "--socket", cfg.socket, "--timeout", cfg.timeout.String())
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
