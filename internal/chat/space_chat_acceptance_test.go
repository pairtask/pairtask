package chat_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

// The writable space tab (#557; the operator, 2026-12-07: "1 tab per
// space", "@builder@daniyar", "just like today in the paired chat").

var (
	selfKey   = reachKey("1")
	bobKey    = reachKey("2")
	carolKey  = reachKey("3")
	daveKey   = reachKey("4")
	twinAKey  = "sha256:aaaa" + strings.Repeat("5", 60)
	twinBKey  = "sha256:bbbb" + strings.Repeat("5", 60)
	spaceSelf = protocol.SpaceWorkspace{Workspace: selfKey, Name: "siamion-mac", Online: true, Agents: []protocol.SpaceAgent{{Name: "claude-1"}}}
)

func spaceContact(key, name string, confirmed bool) protocol.PairingContactView {
	c := contactChatRow(key, name, confirmed)
	c.SpaceManaged = true
	return c
}

// spaceChat opens a space tab whose roster lists machines, with this
// machine's pairing listing holding contacts, and answers the space tab's
// loads of each readable machine's conversation from pages.
func spaceChat(t *testing.T, contacts []protocol.PairingContactView, machines []protocol.SpaceWorkspace, pages map[string][]protocol.ContactMessageView) *chatHarness {
	t.Helper()
	h := spaceTabsHarness(t)
	snapshot := contactChatReply(contacts...)
	snapshot.PairingResult.SelfIdentity = selfKey
	v2Command(h, "/pair status")
	h.reply(pairingChatRequest(h, "status"), snapshot)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(chatKey(tea.KeyEscape, 0))
	updateSpaceTab(h, "active", 1)
	h.reply(h.take(protocol.TypeOperatorSpace), protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{StatusKnown: true,
		People: []protocol.SpacePerson{{Name: "Team", Role: "member", Workspaces: append([]protocol.SpaceWorkspace{spaceSelf}, machines...)}}}})
	for _, c := range contacts {
		if !c.Confirmed {
			continue
		}
		req := h.take(protocol.TypeOperatorContact)
		h.reply(req, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactOp: protocol.ContactOpList, ContactKey: req.ContactKey,
			ContactPage: &protocol.ContactMessagePage{Contact: req.ContactKey, Messages: pages[req.ContactKey]}})
	}
	h.await(func() bool { return h.m.State().InFlight == 0 })
	return h
}

func teamMachines() ([]protocol.PairingContactView, []protocol.SpaceWorkspace) {
	contacts := []protocol.PairingContactView{spaceContact(bobKey, "bob-sandbox", true), spaceContact(carolKey, "carol-mac", true), spaceContact(daveKey, "dave-laptop", false)}
	machines := []protocol.SpaceWorkspace{
		{Workspace: bobKey, Name: "bob-sandbox", Online: true, Agents: []protocol.SpaceAgent{{Name: "builder"}, {Name: "codex-1"}}},
		{Workspace: carolKey, Name: "carol-mac", Agents: []protocol.SpaceAgent{{Name: "reviewer"}}},
		{Workspace: daveKey, Name: "dave-laptop", Agents: []protocol.SpaceAgent{{Name: "tester"}}},
	}
	return contacts, machines
}

func TestSpaceTabPickerOffersEachReachableAgentAsAgentAtMachine(t *testing.T) {
	contacts, machines := teamMachines()
	h := spaceChat(t, contacts, machines, nil)
	v2Type(h, "@")
	p := h.m.State().Picker
	if p == nil {
		t.Fatal("no picker in a space tab")
	}
	for _, want := range []string{"builder@bob-sandbox", "codex-1@bob-sandbox", "operator@bob-sandbox", "reviewer@carol-mac", "operator"} {
		if !slices.Contains(p.Items, want) {
			t.Fatalf("picker lacks %q: %v", want, p.Items)
		}
	}
	if slices.ContainsFunc(p.Items, func(s string) bool { return strings.HasSuffix(s, "@dave-laptop") }) {
		t.Fatalf("an agent of a machine not yet reachable is offered: %v", p.Items)
	}
}

func TestSpaceTabSendsOneMessagePerTaggedMachine(t *testing.T) {
	contacts, machines := teamMachines()
	h := spaceChat(t, contacts, machines, nil)
	v2Type(h, "@builder@bob-sandbox @reviewer@carol-mac @operator please look")
	chatEqual(t, "hint names both machines", strings.Contains(h.m.State().Hint, "bob-sandbox · 2222: builder") && strings.Contains(h.m.State().Hint, "carol-mac · 3333: reviewer"), true)
	h.input(chatKey(tea.KeyEnter, 0))
	first, second := h.take(protocol.TypeOperatorContact), h.take(protocol.TypeOperatorContact)
	if first.ContactKey != bobKey { // sent together; match them by machine
		first, second = second, first
	}
	chatEqual(t, "one send to the first machine named", first.ContactKey, bobKey)
	chatEqual(t, "one to the next", second.ContactKey, carolKey)
	chatEqual(t, "first to its agent", slices.Equal(first.ContactTo, []string{"builder"}), true)
	chatEqual(t, "second to its agent", slices.Equal(second.ContactTo, []string{"reviewer"}), true)
	chatEqual(t, "same text", first.ContactText+"|"+second.ContactText, "please look|please look")
	chatEqual(t, "our operator rides on the first send", first.ContactOperatorHere, true)
	chatEqual(t, "and only on it", second.ContactOperatorHere, false)
	chatEqual(t, "two sends, two IDs", first.MessageID != second.MessageID && first.MessageID != "", true)

	// One refused, one accepted: the draft stays; Enter resends only the
	// refused one, unchanged.
	h.reply(first, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactOp: protocol.ContactOpSend, ContactKey: bobKey,
		ContactMessage: &protocol.ContactMessageView{ID: first.MessageID, Contact: bobKey, Direction: "out", Text: "please look", To: []string{"builder"}, CreatedAt: time.Now()}})
	h.reply(second, protocol.Message{Type: protocol.TypeError, Code: "paused", Detail: "contact paused"})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	chatEqual(t, "draft kept", h.m.State().Draft, "@builder@bob-sandbox @reviewer@carol-mac @operator please look")
	v3Contains(t, h.m.State().Status, "sent to bob-sandbox · 2222")
	v3Contains(t, h.m.State().Status, "not sent to carol-mac · 3333")
	h.input(chatKey(tea.KeyEnter, 0))
	again := h.take(protocol.TypeOperatorContact)
	chatEqual(t, "only the refused machine again", again.ContactKey, carolKey)
	chatEqual(t, "with the same ID", again.MessageID, second.MessageID)
	h.reply(again, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactOp: protocol.ContactOpSend, ContactKey: carolKey,
		ContactMessage: &protocol.ContactMessageView{ID: second.MessageID, Contact: carolKey, Direction: "out", Text: "please look", To: []string{"reviewer"}, CreatedAt: time.Now()}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	chatEqual(t, "draft cleared once both took it", h.m.State().Draft, "")
	v3Contains(t, ansi.Strip(h.m.View().Content), "you → reviewer · carol-mac")
}

func TestSpaceTabRefusesWhatItCannotSend(t *testing.T) {
	contacts, machines := teamMachines()
	h := spaceChat(t, contacts, machines, nil)
	for draft, want := range map[string]string{
		"@builder hi":            "say which machine",
		"@builder@nowhere hi":    "no machine nowhere in this space",
		"@ghost@bob-sandbox hi":  "ghost isn't an agent bob-sandbox · 2222 lists",
		"@tester@dave-laptop hi": "waiting for them to accept",
		"just text":              "tag who gets it",
		"@builder@bob-sandbox":   "message is empty",
		"@operator@bob-sandbox @builder@bob-sandbox hi": "its operator or to its agents, not both",
	} {
		setDraft(h, draft)
		v3Contains(t, h.m.State().Hint, want)
		h.input(chatKey(tea.KeyEnter, 0))
		chatEqual(t, "nothing sent for "+draft, h.m.State().InFlight, 0)
	}
}

// Two machines with the same name: the name names neither, each is named
// by its first four hex, and the picker writes that.
func TestSpaceTabTellsMachinesWithOneNameApartByKey(t *testing.T) {
	h := twoMachines(t, "macbook", "macbook")
	requirePicks(t, h, "a1@aaaa", "b1@bbbb")
	setDraft(h, "@a1@macbook hi")
	v3Contains(t, h.m.State().Hint, "two machines in this space are called macbook")
	setDraft(h, "@a1@aaaa hi")
	v3Contains(t, h.m.State().Hint, "to ⇄ macbook · aaaa: a1")
}

// twoMachines is a space of two machines named nameA and nameB, keys
// starting aaaa and bbbb, each sharing one agent, a1 and b1.
func twoMachines(t *testing.T, nameA, nameB string) *chatHarness {
	t.Helper()
	contacts := []protocol.PairingContactView{spaceContact(twinAKey, nameA, true), spaceContact(twinBKey, nameB, true)}
	machines := []protocol.SpaceWorkspace{
		{Workspace: twinAKey, Name: nameA, Agents: []protocol.SpaceAgent{{Name: "a1"}}},
		{Workspace: twinBKey, Name: nameB, Agents: []protocol.SpaceAgent{{Name: "b1"}}},
	}
	return spaceChat(t, contacts, machines, nil)
}

// requirePicks opens the @ picker and requires each of wants in it.
func requirePicks(t *testing.T, h *chatHarness, wants ...string) []string {
	t.Helper()
	v2Type(h, "@")
	p := h.m.State().Picker
	if p == nil {
		t.Fatal("no picker")
	}
	for _, want := range wants {
		if !slices.Contains(p.Items, want) {
			t.Fatalf("picker lacks %q: %v", want, p.Items)
		}
	}
	return p.Items
}

// The tab shows the machines' conversations merged, each line naming its
// machine, and reading them here marks nothing read.
func TestSpaceTabShowsTheMachinesConversationsMerged(t *testing.T) {
	contacts, machines := teamMachines()
	at := time.Date(2026, 12, 7, 11, 0, 0, 0, time.Local)
	pages := map[string][]protocol.ContactMessageView{
		bobKey:   {{ID: "b1", Contact: bobKey, Direction: "in", From: "builder", Text: "build is green", CreatedAt: at.Add(2 * time.Minute), Cursor: 1}},
		carolKey: {{ID: "c1", Contact: carolKey, Direction: "out", To: []string{"reviewer"}, Text: "review please", CreatedAt: at.Add(time.Minute), Cursor: 1}},
	}
	h := spaceChat(t, contacts, machines, pages)
	screen := ansi.Strip(h.m.View().Content)
	v3Contains(t, screen, "review please")
	v3Contains(t, screen, "build is green")
	if strings.Index(screen, "review please") > strings.Index(screen, "build is green") {
		t.Fatalf("merged conversation out of order:\n%s", screen)
	}
	// One header style everywhere (the chat design, §5).
	v3Contains(t, screen, "you → reviewer · carol-mac  11:01")
	v3Contains(t, screen, "builder · bob-sandbox  11:02")
	chatEqual(t, "no read marks sent from the space view", h.m.State().InFlight, 0)
}

// /agents in a space tab lists its machines, this one first, each with
// the tags that write to its agents.
func TestSpaceTabAgentsListsMachinesAndTags(t *testing.T) {
	contacts, machines := teamMachines()
	h := spaceChat(t, contacts, machines, nil)
	v2Command(h, "/agents")
	screen := ansi.Strip(h.m.View().Content)
	for _, want := range []string{"Agents in", "siamion-mac · 1111 · online · this machine", "@claude-1@here", "bob-sandbox · 2222 · online · can message", "@builder@bob-sandbox", "dave-laptop · 4444 · offline · waiting for them to accept", "@tester@dave-laptop"} {
		v3Contains(t, screen, want)
	}
	if strings.Index(screen, "siamion-mac · 1111 · online") > strings.Index(screen, "bob-sandbox · 2222 · online · can message") {
		t.Fatal("this machine isn't listed first")
	}
}

// setDraft replaces the composer's text with text, as typed.
func setDraft(h *chatHarness, text string) {
	h.t.Helper()
	for range []rune(h.m.State().Draft) {
		h.input(chatKey(tea.KeyBackspace, 0))
	}
	v2Type(h, text)
}

// A send whose answer the connection lost goes again after the reconnect,
// unchanged (the same ID, machine and text), and only once the space's
// roster and this side's pairing listing were read again.
func TestSpaceTabResendsALostSendUnchangedAfterFreshReads(t *testing.T) {
	contacts, machines := teamMachines()
	h := spaceChat(t, contacts, machines, nil)
	sent := sendLost(h, "@builder@bob-sandbox hi")
	reconnectWithCaps(h, append(slices.Clone(protocol.SessionCapabilities), protocol.CapabilitySpaceTabs))
	inbox, history := h.baseline()
	h.reply(inbox, chatInbox())
	h.reply(history, chatHistory())
	snapshot := contactChatReply(contacts...)
	snapshot.PairingResult.SelfIdentity = selfKey
	h.reply(pairingChatRequest(h, "list"), snapshot)
	updateSpaceTab(h, "active", 1)
	roster := h.take(protocol.TypeOperatorSpace)
	noSendYet(t, h, 1) // the roster read, taken and not yet answered
	h.reply(roster, protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{StatusKnown: true,
		People: []protocol.SpacePerson{{Name: "Team", Role: "member", Workspaces: append([]protocol.SpaceWorkspace{spaceSelf}, machines...)}}}})
	resent := takeSend(t, h)
	chatEqual(t, "resent with the same ID", resent.MessageID, sent.MessageID)
	chatEqual(t, "to the same machine", resent.ContactKey, bobKey)
	chatEqual(t, "with the same text", resent.ContactText, "hi")
}

// Reconnected to a broker without space tabs, nothing goes from the old
// roster.
func TestSpaceTabCannotResendAfterSpaceTabsAreGone(t *testing.T) {
	contacts, machines := teamMachines()
	h := spaceChat(t, contacts, machines, nil)
	sendLost(h, "@builder@bob-sandbox hi")
	reconnectWithCaps(h, protocol.SessionCapabilities)
	inbox, history := h.baseline()
	h.reply(inbox, chatInbox())
	h.reply(history, chatHistory())
	snapshot := contactChatReply(contacts...)
	snapshot.PairingResult.SelfIdentity = selfKey
	h.reply(pairingChatRequest(h, "list"), snapshot)
	noSendYet(t, h, 0)
}

// sendLost sends draft from the space tab and returns the send, left
// unanswered.
func sendLost(h *chatHarness, draft string) protocol.Message {
	h.t.Helper()
	setDraft(h, draft)
	h.input(chatKey(tea.KeyEnter, 0))
	sent := h.take(protocol.TypeOperatorContact)
	chatEqual(h.t, "a send", sent.ContactOp, protocol.ContactOpSend)
	return sent
}

// reconnectWithCaps reconnects to a broker serving caps.
func reconnectWithCaps(h *chatHarness, caps []string) {
	h.t.Helper()
	s := newChatScript()
	h.t.Cleanup(func() { s.Close() })
	h.dials <- chatDialResult{wire: s, session: protocol.SessionInfo{SessionID: "next-owner", Epoch: "epoch", Capabilities: caps, OpenedAt: time.Now()}}
	h.wire.Close()
	h.wire = s
}

// noSendYet waits until every request in flight has been seen, beyond
// taken ones the test holds, answers the conversation loads among them, and
// requires that no contact send was.
func noSendYet(t *testing.T, h *chatHarness, taken int) {
	t.Helper()
	h.await(func() bool { return h.m.State().InFlight == len(h.requests)+taken })
	for _, req := range takeAll(h, protocol.TypeOperatorContact) {
		if req.ContactOp == protocol.ContactOpSend {
			t.Fatalf("a send went before the reads were current: %s", req.MessageID)
		}
		h.reply(req, emptyPage(req))
	}
}

// takeAll takes every request of kind seen so far.
func takeAll(h *chatHarness, kind string) []protocol.Message {
	var rest, taken []protocol.Message
	for _, req := range h.requests {
		if req.Type == kind {
			taken = append(taken, req)
		} else {
			rest = append(rest, req)
		}
	}
	h.requests = rest
	return taken
}

// takeSend answers conversation loads until a contact send comes.
func takeSend(t *testing.T, h *chatHarness) protocol.Message {
	t.Helper()
	for range 8 {
		req := h.take(protocol.TypeOperatorContact)
		if req.ContactOp == protocol.ContactOpSend {
			return req
		}
		h.reply(req, emptyPage(req))
	}
	t.Fatal("no send came")
	return protocol.Message{}
}

func emptyPage(req protocol.Message) protocol.Message {
	return protocol.Message{Type: protocol.TypeOperatorContactResult, ContactOp: req.ContactOp, ContactKey: req.ContactKey,
		ContactPage: &protocol.ContactMessagePage{Contact: req.ContactKey}}
}

// A machine the roster no longer lists can't be written to from the tab.
func TestSpaceTabRefusesAMachineThatLeftTheSpace(t *testing.T) {
	contacts, machines := teamMachines()
	h := spaceChat(t, contacts, machines, nil)
	updateSpaceTab(h, "active", 2)
	h.reply(h.take(protocol.TypeOperatorSpace), protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{StatusKnown: true,
		People: []protocol.SpacePerson{{Name: "Team", Role: "member", Workspaces: []protocol.SpaceWorkspace{spaceSelf, machines[1]}}}}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	setDraft(h, "@builder@bob-sandbox hi")
	v3Contains(t, h.m.State().Hint, "no machine bob-sandbox in this space")
	h.input(chatKey(tea.KeyEnter, 0))
	chatEqual(t, "nothing sent", h.m.State().InFlight, 0)
}

// The reviewer's cases on 6e7009a0.

// A refused send isn't tried again to a machine that left the space.
func TestSpaceTabRetryChecksTheMachineIsStillInTheSpace(t *testing.T) {
	contacts, machines := teamMachines()
	h := spaceChat(t, contacts, machines, nil)
	refuseOneOfTwo(h)
	updateSpaceTab(h, "active", 2)
	h.reply(h.take(protocol.TypeOperatorSpace), protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{StatusKnown: true,
		People: []protocol.SpacePerson{{Name: "Team", Role: "member", Workspaces: []protocol.SpaceWorkspace{spaceSelf, machines[0]}}}}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(chatKey(tea.KeyEnter, 0))
	chatEqual(t, "nothing sent to a machine that left", h.m.State().InFlight, 0)
	v3Contains(t, h.m.State().Status, "carol-mac · 3333: no longer in this space")
}

// A machine paused by either side is neither offered nor written to.
func TestSpaceTabPausedMachineCannotBeTargeted(t *testing.T) {
	contacts, machines := teamMachines()
	contacts[0].PeerState = "paused"
	h := spaceChat(t, contacts, machines, nil)
	v2Type(h, "@")
	if p := h.m.State().Picker; p != nil && slices.Contains(p.Items, "builder@bob-sandbox") {
		t.Fatalf("a machine paused by them is offered: %v", p.Items)
	}
	setDraft(h, "@builder@bob-sandbox hi")
	v3Contains(t, h.m.State().Hint, "paused by them")
	h.input(chatKey(tea.KeyEnter, 0))
	chatEqual(t, "nothing sent", h.m.State().InFlight, 0)
}

// One machine's first four hex can be another's name: neither is then
// named by it, and the picker writes what names each alone.
func TestSpaceTabQualifierNeverPointsAtAnotherMachine(t *testing.T) {
	h := twoMachines(t, "alpha", "aaaa")
	if items := requirePicks(t, h, "a1@alpha", "b1@bbbb"); slices.Contains(items, "b1@aaaa") {
		t.Fatalf("picker names a machine by a word another answers to: %v", items)
	}
	setDraft(h, "@b1@aaaa hi")
	v3Contains(t, h.m.State().Hint, "more than one machine here answers to aaaa")
}

// Every send is checked before any goes: one the broker would refuse
// stops them all.
func TestSpaceTabChecksEverySendBeforeAnyGoes(t *testing.T) {
	contacts, machines := teamMachines()
	var many []protocol.SpaceAgent
	var tags []string
	for i := range protocol.ContactAgentsMax + 1 {
		name := "agent-" + strings.Repeat("x", 1) + string(rune('a'+i%26)) + string(rune('a'+i/26))
		many = append(many, protocol.SpaceAgent{Name: name})
		tags = append(tags, "@"+name+"@carol-mac")
	}
	machines[1].Agents = many
	h := spaceChat(t, contacts, machines, nil)
	setDraft(h, "@builder@bob-sandbox "+strings.Join(tags, " ")+" hi")
	h.input(chatKey(tea.KeyEnter, 0))
	chatEqual(t, "no send went", h.m.State().InFlight, 0)
	v3Contains(t, h.m.State().Status, "nothing was sent")
}

// A draft that every machine took clears in its tab even when another tab
// is open by then, so going back can't send it twice.
func TestSpaceTabAcceptedWhileAnotherTabIsOpenClearsTheSavedDraft(t *testing.T) {
	contacts, machines := teamMachines()
	h := spaceChat(t, contacts, machines, nil)
	setDraft(h, "@builder@bob-sandbox hi")
	h.input(chatKey(tea.KeyEnter, 0))
	sent := h.take(protocol.TypeOperatorContact)
	h.input(chatKey(tea.KeyTab, 0))
	if h.m.State().Selected == "space:"+joinedSpaceID {
		t.Fatal("still on the space tab")
	}
	h.reply(sent, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactOp: protocol.ContactOpSend, ContactKey: bobKey,
		ContactMessage: &protocol.ContactMessageView{ID: sent.MessageID, Contact: bobKey, Direction: "out", Text: "hi", CreatedAt: time.Now()}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(chatKey(tea.KeyTab, tea.ModShift))
	chatEqual(t, "back on the space tab", h.m.State().Selected, "space:"+joinedSpaceID)
	chatEqual(t, "its draft cleared", h.m.State().Draft, "")
}

// Commands that act on this machine's own messages don't run in a space
// tab, where those messages aren't shown.
func TestSpaceTabRefusesLocalInboxCommands(t *testing.T) {
	contacts, machines := teamMachines()
	h := spaceChat(t, contacts, machines, nil)
	for _, command := range []string{"/ack all", "/find hello", "/clear"} {
		v2Command(h, command)
		v3Contains(t, h.m.State().Status, "works on this machine's own messages")
		chatEqual(t, "nothing asked for "+command, h.m.State().InFlight, 0)
		chatEqual(t, "no bulk ack for "+command, h.m.State().BulkAck == nil, true)
	}
}

// /agents says a machine's status is unknown when the space's isn't known.
func TestSpaceTabAgentsSaysStatusUnknown(t *testing.T) {
	contacts, machines := teamMachines()
	h := spaceChat(t, contacts, machines, nil)
	updateSpaceTab(h, "active", 2)
	h.reply(h.take(protocol.TypeOperatorSpace), protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{StatusKnown: false,
		People: []protocol.SpacePerson{{Name: "Team", Role: "member", Workspaces: append([]protocol.SpaceWorkspace{spaceSelf}, machines...)}}}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v2Command(h, "/agents")
	screen := ansi.Strip(h.m.View().Content)
	v3Contains(t, screen, "bob-sandbox · 2222 · status unknown")
	if strings.Contains(screen, "bob-sandbox · 2222 · offline") {
		t.Fatal("unknown status reads as offline")
	}
}

// A refused send isn't tried again to an agent its machine no longer lists.
func TestSpaceTabRetryChecksTheAgentIsStillListed(t *testing.T) {
	contacts, machines := teamMachines()
	h := spaceChat(t, contacts, machines, nil)
	refuseOneOfTwo(h)
	machines[1].Agents = []protocol.SpaceAgent{{Name: "someone-else"}}
	updateSpaceTab(h, "active", 2)
	h.reply(h.take(protocol.TypeOperatorSpace), protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{StatusKnown: true,
		People: []protocol.SpacePerson{{Name: "Team", Role: "member", Workspaces: append([]protocol.SpaceWorkspace{spaceSelf}, machines...)}}}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(chatKey(tea.KeyEnter, 0))
	chatEqual(t, "nothing sent to an agent no longer listed", h.m.State().InFlight, 0)
	v3Contains(t, h.m.State().Status, "reviewer no longer listed there")
}

// A settled outcome isn't reported again on every update: what another
// command said stays said.
func TestSpaceTabRefusedSendDoesNotOverwriteOtherStatus(t *testing.T) {
	contacts, machines := teamMachines()
	h := spaceChat(t, contacts, machines, nil)
	refuseOneOfTwo(h)
	v2Command(h, "/ack all")
	v2Type(h, "x")
	h.await(func() bool { return true })
	v3Contains(t, h.m.State().Status, "works on this machine's own messages")
}

// refuseOneOfTwo sends to bob's builder and carol's reviewer: bob takes it,
// carol refuses it.
func refuseOneOfTwo(h *chatHarness) {
	h.t.Helper()
	setDraft(h, "@builder@bob-sandbox @reviewer@carol-mac hi")
	h.input(chatKey(tea.KeyEnter, 0))
	a, b := h.take(protocol.TypeOperatorContact), h.take(protocol.TypeOperatorContact)
	if a.ContactKey != bobKey {
		a, b = b, a
	}
	h.reply(a, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactOp: protocol.ContactOpSend, ContactKey: bobKey,
		ContactMessage: &protocol.ContactMessageView{ID: a.MessageID, Contact: bobKey, Direction: "out", Text: "hi", CreatedAt: time.Now()}})
	h.reply(b, protocol.Message{Type: protocol.TypeError, Code: "paused", Detail: "contact paused"})
	h.await(func() bool { return h.m.State().InFlight == 0 })
}

// While this side reads its pairings again, nothing is sent from a space
// tab: the tab says it is checking, and sends once the listing is in. A
// machine the new listing shows paused is then refused.
func TestSpaceTabWaitsForAPairingReadBeforeSending(t *testing.T) {
	contacts, machines := teamMachines()
	h := spaceChat(t, contacts, machines, nil)
	h.wire.in <- protocol.Message{Type: protocol.TypeEvent, Event: &protocol.SessionEvent{Kind: protocol.EventPairingChanged, Watermark: protocol.Watermark{Epoch: "epoch", Revision: 2}}}
	read := pairingChatRequest(h, "list")
	setDraft(h, "@builder@bob-sandbox hi")
	v3Contains(t, h.m.State().Hint, "checking who can be reached")
	h.input(chatKey(tea.KeyEnter, 0))
	noSendYet(t, h, 1)
	paused := slices.Clone(contacts)
	paused[0].PeerState = "paused"
	snapshot := contactChatReply(paused...)
	snapshot.PairingResult.SelfIdentity = selfKey
	h.reply(read, snapshot)
	h.await(func() bool { return !strings.Contains(h.m.State().Hint, "checking") })
	v3Contains(t, h.m.State().Hint, "paused by them")
	h.input(chatKey(tea.KeyEnter, 0))
	noSendYet(t, h, 0)
}

// The wheel in a space tab scrolls the merged conversation, not this
// machine's own transcript behind it.
func TestReviewSidebarSpaceWheelUsesMergedConversation(t *testing.T) {
	contacts, machines := teamMachines()
	at := time.Date(2026, 12, 7, 11, 0, 0, 0, time.Local)
	var page []protocol.ContactMessageView
	for i := 1; i <= 40; i++ {
		page = append(page, protocol.ContactMessageView{ID: fmt.Sprintf("b%02d", i), Contact: bobKey, Direction: "in", From: "builder",
			Text: fmt.Sprintf("line %02d", i), CreatedAt: at.Add(time.Duration(i) * time.Minute), Cursor: int64(i)})
	}
	h := spaceChat(t, contacts, machines, map[string][]protocol.ContactMessageView{bobKey: page})
	before := ansi.Strip(h.m.View().Content)
	v3Contains(t, before, "line 40")
	h.input(tea.MouseWheelMsg{X: 30, Y: 5, Button: tea.MouseWheelUp})
	after := ansi.Strip(h.m.View().Content)
	if after == before {
		t.Fatal("the wheel didn't move the space conversation")
	}
	chatEqual(t, "this machine's transcript stays put", h.m.State().ScrollOffset, 0)
	h.input(tea.MouseWheelMsg{X: 30, Y: 5, Button: tea.MouseWheelDown})
	chatEqual(t, "the wheel back down returns to the newest", ansi.Strip(h.m.View().Content), before)
}
