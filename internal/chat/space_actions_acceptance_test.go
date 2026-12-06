package chat_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

// spaceAnswer is what a fake space command answers.
type spaceAnswer struct {
	text string
	err  error
	mark string // a leave preview's map
}

// fakeSpaces stands in for `pairtask space` on the host: it records each
// command and answers what the test set for its verb.
type fakeSpaces struct {
	asked     chan chat.SpaceActionRequest
	answers   map[string]spaceAnswer
	hold      chan struct{} // when set, each command waits for it or for its context
	cancelled chan struct{} // closed when a held command saw its context end
}

func newFakeSpaces(answers map[string]spaceAnswer) *fakeSpaces {
	return &fakeSpaces{asked: make(chan chat.SpaceActionRequest, 8), answers: answers}
}

func (f *fakeSpaces) run(ctx context.Context, req chat.SpaceActionRequest) (chat.SpaceActionResult, error) {
	f.asked <- req
	if f.hold != nil {
		select {
		case <-f.hold:
		case <-ctx.Done():
			close(f.cancelled)
			return chat.SpaceActionResult{}, ctx.Err()
		}
	}
	a := f.answers[req.Verb]
	return chat.SpaceActionResult{Text: a.text, Mark: a.mark}, a.err
}

func (f *fakeSpaces) next(t *testing.T) chat.SpaceActionRequest {
	t.Helper()
	select {
	case req := <-f.asked:
		return req
	case <-time.After(2 * time.Second):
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
	h.input(tea.WindowSizeMsg{Width: 60, Height: 40})
	return h
}

// screen is what the operator sees, with every gap removed, so text wrapped
// across rows reads whole.
func screen(h *chatHarness) string {
	return strings.Join(strings.Fields(ansi.Strip(h.m.View().Content)), "")
}

// shows waits until text, gaps removed, is on the screen.
func shows(h *chatHarness, text string) {
	h.t.Helper()
	want := strings.Join(strings.Fields(text), "")
	h.await(func() bool { return strings.Contains(screen(h), want) })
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

func TestSpaceInviteIsShownWholeAndNeverSent(t *testing.T) {
	secret := "https://book.example/join#" + strings.Repeat("t0ken", 36) + "-end-of-the-link"
	f := newFakeSpaces(map[string]spaceAnswer{"invite": {text: "Invite link (one-time; send it privately):\n  " + secret}})
	h := spaceActionHarness(t, f)
	v2Command(h, "/invite")
	shows(h, secret)
	chatEqual(t, "verb", f.next(t).Verb, "invite")
	for _, req := range h.requests {
		raw, _ := json.Marshal(req)
		if strings.Contains(string(raw), "end-of-the-link") {
			t.Fatalf("the invite went to the broker: %s", raw)
		}
	}
	raw, _ := json.Marshal(h.m.State())
	if strings.Contains(string(raw), "end-of-the-link") {
		t.Fatal("the invite is kept in the chat's state")
	}
	h.input(tea.KeyPressMsg{Code: 'c', Text: "c"})
	h.await(func() bool { return h.m.State().Status == "Invite link copied" })
	h.input(chatKey(tea.KeyEscape, 0))
	h.await(func() bool { return !strings.Contains(screen(h), "end-of-the-link") })
}

func TestSpaceRequestsShowEveryRequest(t *testing.T) {
	list := "a1b2c3d4e5f6  join   person 0123456789ab  name \"Ada\"  invite valid\nb2c3d4e5f6a1  join   person 123456789abc  name \"Grace\"  invite valid\nc3d4e5f6a1b2  leave  person 23456789abcd"
	f := newFakeSpaces(map[string]spaceAnswer{"requests": {text: list}})
	h := spaceActionHarness(t, f)
	v2Command(h, "/requests")
	for _, line := range strings.Split(list, "\n") {
		shows(h, line)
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

func TestSpaceLeaveShowsEveryMachineThenNeedsTheSpacesName(t *testing.T) {
	preview := "Leave Engineering: you (Ada) with your 6 machines:"
	for _, m := range []string{"ada-macbook", "ada-sandbox", "ada-travel-laptop", "ada-desktop-at-home", "ada-build-box", "ada-old-mini"} {
		preview += "\n  " + m
	}
	f := newFakeSpaces(map[string]spaceAnswer{"leave": {text: preview, mark: "2:aa"}})
	h := spaceActionHarness(t, f)
	v2Command(h, "/leave")
	for _, line := range strings.Split(preview, "\n") {
		shows(h, line)
	}
	chatEqual(t, "the preview only describes", f.next(t).Confirm, false)
	v2Command(h, "/leave engineering")
	h.await(func() bool { return strings.Contains(h.m.State().Status, "type the space's name exactly") })
	f.none(t)
	f.answers["leave"] = spaceAnswer{text: "Left Engineering. Direct pairings stay."}
	spaceRun(h, "/leave Engineering", "Left Engineering")
	confirm := f.next(t)
	chatEqual(t, "the name confirms", confirm.Confirm, true)
	chatEqual(t, "it leaves only at the previewed map", confirm.Mark, "2:aa")
}

func TestSpaceLeaveNameWithoutAPreviewLeavesNothing(t *testing.T) {
	f := newFakeSpaces(map[string]spaceAnswer{"leave": {text: "Left Engineering."}})
	h := spaceActionHarness(t, f)
	v2Command(h, "/leave Engineering")
	h.await(func() bool { return strings.Contains(h.m.State().Status, "run /leave first") })
	f.none(t)
}

func TestSpaceLeavePreviewEndsWithANewMap(t *testing.T) {
	f := newFakeSpaces(map[string]spaceAnswer{"leave": {text: "Leave Engineering: you (Ada) with 1 machine."}})
	h := spaceActionHarness(t, f)
	v2Command(h, "/leave")
	shows(h, "with 1 machine")
	f.next(t)
	updateSpaceTab(h, "active", 2)
	h.reply(h.take(protocol.TypeOperatorSpace), spacePeople("Ada"))
	v2Command(h, "/leave Engineering")
	h.await(func() bool { return strings.Contains(h.m.State().Status, "run /leave first") })
	f.none(t)
}

func TestSpaceOneCommandAtATime(t *testing.T) {
	f := newFakeSpaces(map[string]spaceAnswer{"share": {text: "Listed"}})
	f.hold, f.cancelled = make(chan struct{}), make(chan struct{})
	h := spaceActionHarness(t, f)
	v2Command(h, "/share codex-1")
	f.next(t)
	v2Command(h, "/share codex-2")
	h.await(func() bool { return strings.Contains(h.m.State().Status, "an action is running") })
	f.none(t)
	close(f.hold)
	h.await(func() bool { return strings.Contains(h.m.State().Status, "Listed") })
}

func TestSpaceResultFromAnotherTabIsDropped(t *testing.T) {
	f := newFakeSpaces(map[string]spaceAnswer{"invite": {text: "Invite link (one-time; send it privately):\n  https://book.example/join#dropped-link"}})
	f.hold, f.cancelled = make(chan struct{}), make(chan struct{})
	h := spaceActionHarness(t, f)
	v2Command(h, "/invite")
	f.next(t)
	v2Command(h, "/chat all")
	h.await(func() bool { return h.m.State().SelectedAll })
	close(f.hold)
	h.await(func() bool { return !strings.Contains(h.m.State().Status, "/invite") })
	h.input(chatKey(tea.KeyTab, 0))
	h.await(func() bool { return h.m.State().Selected == "space:"+joinedSpaceID })
	if strings.Contains(screen(h), "dropped-link") {
		t.Fatal("an invite shown after its tab was left")
	}
}

func TestSpaceCommandEndsWithTheChat(t *testing.T) {
	f := newFakeSpaces(nil)
	f.hold, f.cancelled = make(chan struct{}), make(chan struct{})
	h := spaceActionHarness(t, f)
	v2Command(h, "/invite")
	f.next(t)
	h.input(chatKey('q', tea.ModCtrl))
	select {
	case <-f.cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("quitting the chat left its space command running")
	}
}

func TestSpaceLeaveByTheOwnerPointsToUnbind(t *testing.T) {
	refusal := "you own Engineering and can't leave it; take one machine out with: pairtask space unbind WORKSPACE --space " + joinedSpaceID
	f := newFakeSpaces(map[string]spaceAnswer{"leave": {err: errors.New(refusal)}})
	h := spaceActionHarness(t, f)
	spaceRun(h, "/leave", "pairtask space unbind")
	chatEqual(t, "the owner's preview is refused", f.next(t).Confirm, false)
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

// A preview read while the map changed must not let the name confirm the
// newer map (codex-1).
func TestSpacePreviewCannotBlessANewerMap(t *testing.T) {
	f := newFakeSpaces(map[string]spaceAnswer{"leave": {text: "Leave Engineering: you (Ada) with 1 machine.", mark: "1:aa"}})
	f.hold, f.cancelled = make(chan struct{}), make(chan struct{})
	h := spaceActionHarness(t, f)
	v2Command(h, "/leave")
	f.next(t)
	updateSpaceTab(h, "active", 2)
	h.reply(h.take(protocol.TypeOperatorSpace), spacePeople("Ada"))
	close(f.hold)
	h.await(func() bool { return strings.Contains(h.m.State().Status, "the space changed while it ran") })
	v2Command(h, "/leave Engineering")
	h.await(func() bool { return strings.Contains(h.m.State().Status, "run /leave first") })
	f.none(t)
}

func TestSpaceAnyOtherCommandEndsTheLeavePreview(t *testing.T) {
	f := newFakeSpaces(map[string]spaceAnswer{"leave": {text: "Leave Engineering.", mark: "1:aa"}, "share": {text: "Listed"}})
	h := spaceActionHarness(t, f)
	v2Command(h, "/leave")
	shows(h, "Leave Engineering.")
	f.next(t)
	spaceRun(h, "/share codex-1", "Listed")
	f.next(t)
	v2Command(h, "/leave Engineering")
	h.await(func() bool { return strings.Contains(h.m.State().Status, "run /leave first") })
	f.none(t)
}

// A lost link ends the space tab's result panel and its copy, refuses new
// commands until the broker is back, and drops a late outcome.
func TestSpaceDisconnectClearsTheResultAndLateOutcomes(t *testing.T) {
	f := newFakeSpaces(map[string]spaceAnswer{"invite": {text: "Invite link (one-time; send it privately):\n  https://book.example/join#gone-with-the-link"}})
	h := spaceActionHarness(t, f)
	v2Command(h, "/invite")
	shows(h, "gone-with-the-link")
	f.next(t)
	f.hold, f.cancelled = make(chan struct{}), make(chan struct{})
	h.input(chat.ClosedMsg{Gen: 1, Err: errors.New("link lost")})
	h.await(func() bool { return !strings.Contains(screen(h), "gone-with-the-link") })
	h.input(tea.KeyPressMsg{Code: 'c', Text: "c"})
	if h.m.State().Status == "Invite link copied" {
		t.Fatal("a closed panel's link was copied")
	}
	v2Command(h, "/invite")
	h.await(func() bool { return strings.Contains(h.m.State().Status, "waits for the broker") })
	f.none(t)
}

func TestSpaceOutcomeAcrossADisconnectIsDropped(t *testing.T) {
	f := newFakeSpaces(map[string]spaceAnswer{"invite": {text: "https://book.example/join#late-link"}})
	f.hold, f.cancelled = make(chan struct{}), make(chan struct{})
	h := spaceActionHarness(t, f)
	v2Command(h, "/invite")
	f.next(t)
	h.input(chat.ClosedMsg{Gen: 1, Err: errors.New("link lost")})
	close(f.hold)
	h.await(func() bool { return !strings.Contains(h.m.State().Status, "/invite") })
	if strings.Contains(screen(h), "late-link") || h.m.State().Panel != "" {
		t.Fatal("an outcome from before the disconnect was shown")
	}
}
