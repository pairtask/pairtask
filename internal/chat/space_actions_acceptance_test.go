package chat_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

// spaceAnswer is what a fake space command answers.
type spaceAnswer struct {
	text string
	err  error
}

// fakeSpaces stands in for `pairtask space` on the host: it records each
// command and answers what the test set for its verb.
type fakeSpaces struct {
	asked   chan chat.SpaceActionRequest
	answers map[string]spaceAnswer
}

func newFakeSpaces(answers map[string]spaceAnswer) *fakeSpaces {
	return &fakeSpaces{asked: make(chan chat.SpaceActionRequest, 8), answers: answers}
}

func (f *fakeSpaces) run(_ context.Context, req chat.SpaceActionRequest) (string, error) {
	f.asked <- req
	a := f.answers[req.Verb]
	return a.text, a.err
}

func (f *fakeSpaces) next(t *testing.T) chat.SpaceActionRequest {
	t.Helper()
	select {
	case req := <-f.asked:
		return req
	default:
	}
	t.Fatal("no space command ran")
	return chat.SpaceActionRequest{}
}

func (f *fakeSpaces) none(t *testing.T) {
	t.Helper()
	select {
	case req := <-f.asked:
		t.Fatalf("a space command ran: %+v", req)
	default:
	}
}

// spaceActionHarness opens an active space tab with fake space commands.
func spaceActionHarness(t *testing.T, f *fakeSpaces) *chatHarness {
	t.Helper()
	caps := append(slices.Clone(protocol.SessionCapabilities), protocol.CapabilitySpaceTabs)
	var action chat.SpaceAction
	if f != nil {
		action = f.run
	}
	h := newChatHarnessWith(t, chat.DefaultBounds(), caps, func(o *chat.Options) { o.SpaceAction = action })
	i, history := h.baseline()
	h.reply(i, chatInbox())
	h.reply(history, chatHistory())
	h.reply(h.take(protocol.TypeOperatorSpace), protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	updateSpaceTab(h, "active", 1)
	h.await(func() bool { return h.m.State().Selected == "space:"+joinedSpaceID })
	h.reply(h.take(protocol.TypeOperatorSpace), spacePeople("Ada"))
	h.await(func() bool { return h.m.State().InFlight == 0 })
	return h
}

// spaceRun types a space command and waits for its outcome on the status
// line.
func spaceRun(h *chatHarness, line, want string) {
	h.t.Helper()
	v2Command(h, line)
	h.await(func() bool { return strings.Contains(h.m.State().Status, want) })
}

func TestSpaceShareRunsForTheTabsSpaceAndRereadsIt(t *testing.T) {
	f := newFakeSpaces(map[string]spaceAnswer{"share": {text: "Listed in the space: codex-1"}})
	h := spaceActionHarness(t, f)
	spaceRun(h, "/share codex-1", "Listed in the space: codex-1")
	req := f.next(t)
	chatEqual(t, "verb", req.Verb, "share")
	chatEqual(t, "space", req.Space, joinedSpaceID)
	chatEqual(t, "agent", strings.Join(req.Words, " "), "codex-1")
	reread := h.take(protocol.TypeOperatorSpace).SpaceRequest.Op
	if reread != protocol.SpaceOpMapPeople && reread != protocol.SpaceOpMapStatus {
		t.Fatalf("the space isn't read again after a change: %s", reread)
	}
}

func TestSpaceUnshareSaysWhyItFailed(t *testing.T) {
	f := newFakeSpaces(map[string]spaceAnswer{"unshare": {err: errors.New("codex-9 isn't one of this workspace's agents")}})
	h := spaceActionHarness(t, f)
	spaceRun(h, "/unshare codex-9", "/unshare: codex-9 isn't one of this workspace's agents")
	chatEqual(t, "agent", strings.Join(f.next(t).Words, " "), "codex-9")
}

func TestSpaceShareNeedsOneAgent(t *testing.T) {
	f := newFakeSpaces(nil)
	h := spaceActionHarness(t, f)
	v2Command(h, "/share a b")
	h.await(func() bool { return strings.Contains(h.m.State().Status, "name one AGENT") })
	f.none(t)
}

func TestSpaceInviteIsShownOnceAndNeverSent(t *testing.T) {
	const secret = "https://book.example/join#token-not-for-anyone-else"
	f := newFakeSpaces(map[string]spaceAnswer{"invite": {text: "Invite link (one-time; send it privately):\n  " + secret}})
	h := spaceActionHarness(t, f)
	spaceRun(h, "/invite", secret)
	chatEqual(t, "verb", f.next(t).Verb, "invite")
	for _, req := range h.requests {
		raw, _ := json.Marshal(req)
		if strings.Contains(string(raw), "token-not-for-anyone-else") {
			t.Fatalf("the invite went to the broker: %s", raw)
		}
	}
	state := h.m.State()
	state.Status = ""
	raw, _ := json.Marshal(state)
	if strings.Contains(string(raw), "token-not-for-anyone-else") {
		t.Fatal("the invite is kept beyond the status line")
	}
}

func TestSpaceRequestsAreTheOwners(t *testing.T) {
	f := newFakeSpaces(map[string]spaceAnswer{"requests": {err: errors.New("space: directory answered 403 forbidden")}})
	h := spaceActionHarness(t, f)
	spaceRun(h, "/requests", "/requests: only the space's owner approves joins")
}

func TestSpaceApproveOnAManagedSpacePointsToTheAdmin(t *testing.T) {
	refusal := "space " + joinedSpaceID + " is managed by its Pairbook: an admin approves joins in its admin pages"
	f := newFakeSpaces(map[string]spaceAnswer{"approve": {err: errors.New(refusal)}})
	h := spaceActionHarness(t, f)
	spaceRun(h, "/approve 1a2b3c", "an admin approves joins in its admin pages")
	chatEqual(t, "person", strings.Join(f.next(t).Words, " "), "1a2b3c")
}

func TestSpaceLeaveAsksThenNeedsTheSpacesName(t *testing.T) {
	f := newFakeSpaces(map[string]spaceAnswer{"leave": {text: "Leave Engineering: you (Ada) and your 2 machines. Direct pairings stay."}})
	h := spaceActionHarness(t, f)
	spaceRun(h, "/leave", "To leave, type /leave followed by the space's name")
	chatEqual(t, "asking only describes", f.next(t).Confirm, false)
	v2Command(h, "/leave engineering")
	h.await(func() bool { return strings.Contains(h.m.State().Status, "type the space's name exactly") })
	f.none(t)
	spaceRun(h, "/leave Engineering", "Direct pairings stay")
	chatEqual(t, "the name confirms", f.next(t).Confirm, true)
}

func TestSpaceLeaveByTheOwnerPointsToUnbind(t *testing.T) {
	refusal := "you own Engineering and can't leave it; take one machine out with: pairtask space unbind WORKSPACE --space " + joinedSpaceID
	f := newFakeSpaces(map[string]spaceAnswer{"leave": {err: errors.New(refusal)}})
	h := spaceActionHarness(t, f)
	spaceRun(h, "/leave Engineering", "pairtask space unbind")
}

func TestSpaceCommandsOnAnOlderBrokerAskForAnUpdate(t *testing.T) {
	f := newFakeSpaces(map[string]spaceAnswer{"share": {err: errors.New("malformed_frame: unknown space op map_share")}})
	h := spaceActionHarness(t, f)
	spaceRun(h, "/share codex-1", "this broker doesn't support that; update Pairtask")
}

func TestSpaceCommandsNeedASpaceTab(t *testing.T) {
	f := newFakeSpaces(nil)
	h := spaceActionHarness(t, f)
	v2Command(h, "/chat all")
	h.await(func() bool { return h.m.State().SelectedAll })
	v2Command(h, "/share codex-1")
	h.await(func() bool { return strings.Contains(h.m.State().Status, "works in a team space's tab") })
	f.none(t)
}

func TestSpaceCommandsNeedTheHost(t *testing.T) {
	h := spaceActionHarness(t, nil)
	v2Command(h, "/invite")
	h.await(func() bool { return strings.Contains(h.m.State().Status, "isn't available in this chat") })
}
