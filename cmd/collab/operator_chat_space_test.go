package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/pairbook"
)

// A space tab's command is the CLI's own, for that space, on the chat's
// socket.
func TestChatSpaceCommandsAreTheCLIsForTheTabsSpace(t *testing.T) {
	cfg := chatConfig{socket: "/run/op.sock", timeout: 5 * time.Second}
	space := "0123456789abcdef0123456789abcdef"
	for _, tc := range []struct {
		req  chat.SpaceActionRequest
		want string
	}{
		{chat.SpaceActionRequest{Verb: "share", Space: space, Words: []string{"codex-1"}}, "share codex-1 --space " + space + " --socket /run/op.sock --timeout 5s"},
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
	path, seen := pairingCLISocket(t, shareReplies(t))
	out, err := shareFromChat(path)
	if err != nil || !strings.Contains(out.Text, "Listed in "+commandSpaceID+": codex-1") {
		t.Fatalf("share: %q, %v", out, err)
	}
	if share := sharedRequest(t, seen); share.Space != commandSpaceID || share.Agent != "codex-1" {
		t.Fatalf("share request: %+v", share)
	}
}

// shareReplies answers the pin list and a share; anything else is refused.
func shareReplies(t *testing.T) func(map[string]any) map[string]any {
	return func(req map[string]any) map[string]any {
		switch decodeSpaceCLI(t, req).Op {
		case protocol.SpaceOpList:
			return spaceCLIResult()
		case protocol.SpaceOpMapShare:
			return map[string]any{"type": protocol.TypeOperatorSpaceResult, "space_result": map[string]any{"shares": []any{"codex-1"}}}
		}
		return map[string]any{"type": protocol.TypeError, "code": protocol.ErrSpace, "detail": "unexpected"}
	}
}

// shareFromChat runs the chat's /share codex-1 for the fixture's space.
func shareFromChat(path string) (chat.SpaceActionResult, error) {
	action := chatSpaceAction(chatConfig{socket: path, timeout: 5 * time.Second})
	return action(context.Background(), chat.SpaceActionRequest{Verb: "share", Space: commandSpaceID, Words: []string{"codex-1"}})
}

// sharedRequest is the share the broker was sent, of all it received.
func sharedRequest(t *testing.T, seen <-chan map[string]any) protocol.SpaceRequest {
	t.Helper()
	var share protocol.SpaceRequest
	for len(seen) > 0 {
		if r := decodeSpaceCLI(t, <-seen); r.Op == protocol.SpaceOpMapShare {
			share = r
		}
	}
	return share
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
	_, err := shareFromChat(path)
	if err == nil {
		t.Fatal("a refused share answered without an error")
	}
	if !refusalOnly(err.Error()) {
		t.Fatalf("refusal: %v", err)
	}
}

// refusalOnly: the broker's refusal, without the CLI's "space share:" prefix.
func refusalOnly(msg string) bool {
	return strings.Contains(msg, "unknown space op map_share") && !strings.HasPrefix(msg, "space share:")
}

// socket answers a leave fixture's pin and current map, and records the
// changes submitted.
func (f leaveReviewFixture) socket(t *testing.T) (string, <-chan map[string]any) {
	t.Helper()
	pin := map[string]any{"space": commandSpaceID, "owner": pairbook.KeyID(f.signed.Owner), "directory": "https://directory.example", "name": "Fixture Space"}
	record, err := json.Marshal(f.signed)
	offlineOK(t, err)
	mark := f.signed.SpaceMap.Mark()
	current := map[string]any{"type": protocol.TypeOperatorSpaceResult, "space_result": map[string]any{"record": json.RawMessage(record), "mark": map[string]any{"version": mark.Version, "digest": hex.EncodeToString(mark.Digest[:])}}}
	return pairingCLISocket(t, func(req map[string]any) map[string]any {
		switch decodeSpaceCLI(t, req).Op {
		case protocol.SpaceOpList:
			return map[string]any{"type": protocol.TypeOperatorSpaceResult, "space_result": map[string]any{"pins": []any{pin}}}
		case protocol.SpaceOpMapCurrent:
			return current
		case protocol.SpaceOpMapSubmit:
			return map[string]any{"type": protocol.TypeOperatorSpaceResult}
		}
		return map[string]any{"type": protocol.TypeError, "code": protocol.ErrSpace}
	})
}

func submitted(t *testing.T, seen <-chan map[string]any) []pairbook.SignedChange {
	t.Helper()
	var out []pairbook.SignedChange
	for len(seen) > 0 {
		if r := decodeSpaceCLI(t, <-seen); r.Op == protocol.SpaceOpMapSubmit {
			var ch pairbook.SignedChange
			offlineOK(t, json.Unmarshal(r.Record, &ch))
			out = append(out, ch)
		}
	}
	return out
}

// leaveHost is the chat's real host path for /leave against a test broker
// holding a signed map with this person in it.
type leaveHost struct {
	f      leaveReviewFixture
	seen   <-chan map[string]any
	action chat.SpaceAction
}

func newLeaveHost(t *testing.T) leaveHost {
	t.Helper()
	f := leaveReviewMember(t, false)
	path, seen := f.socket(t)
	return leaveHost{f: f, seen: seen, action: chatSpaceAction(chatConfig{socket: path, timeout: 5 * time.Second})}
}

func (h leaveHost) preview(t *testing.T) chat.SpaceActionResult {
	t.Helper()
	res, err := h.action(context.Background(), chat.SpaceActionRequest{Verb: "leave", Space: commandSpaceID})
	offlineOK(t, err)
	return res
}

// isLeaveAt: changes is one leave based on exactly the map mark.
func isLeaveAt(changes []pairbook.SignedChange, mark pairbook.Mark) bool {
	if len(changes) != 1 {
		return false
	}
	return changes[0].Action == pairbook.ChangeLeave && changes[0].Base == mark
}

// The chat's /leave preview is the CLI's own description, read from the
// map it names, and sends nothing.
func TestChatLeavePreviewNamesWhoLeavesAndItsMap(t *testing.T) {
	h := newLeaveHost(t)
	preview := h.preview(t)
	for _, want := range []string{"Fixture Space", "Fixture Member", h.f.own[0], h.f.own[1], "Direct pairings stay"} {
		if !strings.Contains(preview.Text, want) {
			t.Errorf("preview %q lacks %q", preview.Text, want)
		}
	}
	if preview.Mark != markText(h.f.signed.SpaceMap.Mark()) {
		t.Fatalf("preview mark %q", preview.Mark)
	}
	if n := len(submitted(t, h.seen)); n != 0 {
		t.Fatalf("the preview submitted %d changes", n)
	}
}

// Leaving at the previewed map submits one leave based on exactly it.
func TestChatLeaveAtThePreviewedMap(t *testing.T) {
	h := newLeaveHost(t)
	preview := h.preview(t)
	submitted(t, h.seen)
	_, err := h.action(context.Background(), chat.SpaceActionRequest{Verb: "leave", Space: commandSpaceID, Confirm: true, Mark: preview.Mark})
	offlineOK(t, err)
	changes := submitted(t, h.seen)
	if !isLeaveAt(changes, h.f.signed.SpaceMap.Mark()) {
		t.Fatalf("leave submitted %+v", changes)
	}
	offlineOK(t, h.f.verified.CheckChange(changes[0], time.Now()))
}

// A map that moved since the preview refuses the leave, so a machine added
// meanwhile is never taken out unseen.
func TestChatLeaveRefusesAChangedMap(t *testing.T) {
	f := leaveReviewMember(t, false)
	path, seen := f.socket(t)
	action := chatSpaceAction(chatConfig{socket: path, timeout: 5 * time.Second})
	_, err := action(context.Background(), chat.SpaceActionRequest{Verb: "leave", Space: commandSpaceID, Confirm: true, Mark: "1:00"})
	if !errors.Is(err, errSpaceChanged) {
		t.Fatalf("changed map: %v", err)
	}
	if n := len(submitted(t, seen)); n != 0 {
		t.Fatalf("a changed map submitted %d changes", n)
	}
}

func TestChatLeaveRefusesTheOwner(t *testing.T) {
	f := leaveReviewMember(t, true)
	path, _ := f.socket(t)
	action := chatSpaceAction(chatConfig{socket: path, timeout: 5 * time.Second})
	_, err := action(context.Background(), chat.SpaceActionRequest{Verb: "leave", Space: commandSpaceID})
	if err == nil || !strings.Contains(err.Error(), "pairtask space unbind") {
		t.Fatalf("owner preview: %v", err)
	}
}
