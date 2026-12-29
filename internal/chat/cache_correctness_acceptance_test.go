package chat

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

func cacheAcceptanceEntry(t *testing.T) (*Model, *entry) {
	t.Helper()
	m := performanceModel(t, 1)
	m.view.following = true
	e := m.timeline.order[0]
	e.msg.Payload = json.RawMessage(`{"text":"cache marker"}`)
	e.hash = bodyHash(e.msg.Payload)
	return m, e
}

func cacheAcceptanceText(m *Model) string { return ansi.Strip(m.View().Content) }

func TestChatCacheAcceptanceReceivedMetadataRefreshes(t *testing.T) {
	cases := []struct {
		name, want string
		change     func(*Model, *entry)
	}{
		{"ack-confirmed", "", func(_ *Model, e *entry) { e.operatorStage = protocol.StageAgentAcknowledged }},
		{"ack-queued", AckQueued, func(m *Model, e *entry) { m.inbox.queuedAcks[e.msg.MessageID] = &queuedAck{} }},
		{"receipt-failure", "receipt failed", func(_ *Model, e *entry) { e.receipt = ReceiptFailed }},
		{"conflict", "CONFLICT", func(_ *Model, e *entry) { e.conflict = true }},
		{"history-gap", "older messages may be missing", func(_ *Model, e *entry) { e.gapBelow = true }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, e := cacheAcceptanceEntry(t)
			_ = m.View()
			tc.change(m, e)
			m.Update(statusTick{})
			got := cacheAcceptanceText(m)
			if tc.want == "" && strings.Contains(got, "▌") {
				t.Fatalf("acknowledged message kept its ack bar:\n%s", got)
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("updated metadata missing %q:\n%s", tc.want, got)
			}
		})
	}
}

func TestChatCacheAcceptanceQueuedAckReasonRefreshes(t *testing.T) {
	m, e := cacheAcceptanceEntry(t)
	q := &queuedAck{}
	m.inbox.queuedAcks[e.msg.MessageID] = q
	_ = m.View()
	q.suspended = "disconnected"
	m.Update(statusTick{})
	if got := cacheAcceptanceText(m); !strings.Contains(got, "suspended: disconnected") {
		t.Fatalf("stale queued acknowledgment:\n%s", got)
	}
	delete(m.inbox.queuedAcks, e.msg.MessageID)
	m.Update(statusTick{})
	if got := cacheAcceptanceText(m); strings.Contains(got, "suspended:") || !strings.Contains(got, "▌") {
		t.Fatalf("removed acknowledgment remained visible:\n%s", got)
	}
}

func TestChatCacheAcceptanceSentClaimsAndStagesRefresh(t *testing.T) {
	m, e := cacheAcceptanceEntry(t)
	e.direction = "sent"
	_ = m.View()
	m.claims.set(&protocol.OperatorSnapshot{Claims: []protocol.ClaimSet{{OperatorMessageID: e.msg.MessageID, ClaimPage: protocol.ClaimPage{Claims: []protocol.Claim{{AgentID: "reviewer", Task: "cache-review", Role: protocol.RoleOwner, State: protocol.ClaimActive}}}}}})
	e.applyStage(protocol.RecipientStage{AgentID: "reviewer", Stage: protocol.StageAgentAcknowledged}, protocol.Watermark{Epoch: "e", Revision: 1})
	m.Update(statusTick{})
	got := cacheAcceptanceText(m)
	for _, want := range []string{"reviewer: cache review", "seen by reviewer"} {
		if !strings.Contains(got, want) {
			t.Fatalf("updated sent row missing %q:\n%s", want, got)
		}
	}
	m.claims.set(&protocol.OperatorSnapshot{})
	m.timeline.resetStages()
	m.Update(statusTick{})
	got = cacheAcceptanceText(m)
	if strings.Contains(got, "cache review") || strings.Contains(got, "seen by") {
		t.Fatalf("removed claim/stage still cached:\n%s", got)
	}
}

func TestChatCacheAcceptanceOmittedBodyAndReplyResolve(t *testing.T) {
	m, e := cacheAcceptanceEntry(t)
	e.omitted = true
	e.msg.InReplyTo = "parent"
	_ = m.View()
	fresh := newEntry(e.msg, e.direction, false)
	m.timeline.upsert(fresh)
	parent := newEntry(protocol.Message{MessageID: "parent", Seq: 0, From: "operator", To: "agent", Payload: json.RawMessage(`{"text":"parent message"}`)}, "sent", false)
	m.timeline.insert(parent)
	m.Update(statusTick{})
	cacheAcceptanceTextChecks(t, cacheAcceptanceText(m), map[string]bool{
		"cache marker":          true,
		"↳ you: parent message": true,
		"text not available":    false,
		`re "parent" (claim)`:   false,
	})
}

func TestChatCacheAcceptanceArrivalPreservesAnchor(t *testing.T) {
	m := performanceModel(t, 100)
	_ = m.View()
	before := m.transcriptWindow(m.layout().transcript)
	anchor := m.view
	msg := protocol.Message{MessageID: "late", Seq: 101, From: "agent", To: "operator", Payload: json.RawMessage(`{"text":"late arrival"}`)}
	m.timeline.insert(newEntry(msg, "received", false))
	m.Update(statusTick{})
	after := m.transcriptWindow(m.layout().transcript)
	if strings.Join(rowTexts(before), "\n") != strings.Join(rowTexts(after), "\n") || m.view != anchor {
		t.Fatal("arrival moved cached scroll anchor")
	}
}

func TestChatCacheAcceptanceResizePreservesAnchor(t *testing.T) {
	m := performanceModel(t, 100)
	_ = m.View()
	before := m.transcriptWindow(m.layout().transcript)
	anchor := m.view
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 36})
	if m.view != anchor {
		t.Fatal("resize lost logical anchor")
	}
	cacheAcceptanceWidth(t, m, 60)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 36})
	restored := m.transcriptWindow(m.layout().transcript)
	if strings.Join(rowTexts(before), "\n") != strings.Join(rowTexts(restored), "\n") {
		t.Fatal("resize roundtrip changed anchored text")
	}
}

func TestChatCacheAcceptanceWarmInteractionAllocationBudget(t *testing.T) {
	m := performanceModel(t, 1000)
	_ = m.View()
	// This deliberately broad allocation budget catches rebuilding thousands
	// of markdown bodies without relying on scheduler-sensitive timing limits.
	allocations := testing.AllocsPerRun(3, func() {
		m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp, Y: 5})
		_ = m.View()
		m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown, Y: 5})
		_ = m.View()
	})
	if allocations > 100000 {
		t.Fatalf("warm up/down interaction allocates %.0f objects; budget 100000", allocations)
	}
}

func cacheAcceptanceWidth(t *testing.T, m *Model, width int) {
	t.Helper()
	for _, row := range strings.Split(cacheAcceptanceText(m), "\n") {
		if ansi.StringWidth(row) > width {
			t.Fatalf("stale wide row after resize: %q", row)
		}
	}
}

func cacheAcceptanceTextChecks(t *testing.T, text string, checks map[string]bool) {
	t.Helper()
	for fragment, present := range checks {
		if strings.Contains(text, fragment) != present {
			t.Fatalf("fragment %q presence should be %v:\n%s", fragment, present, text)
		}
	}
}

func TestChatCompactSentStatus(t *testing.T) {
	m, e := cacheAcceptanceEntry(t)
	e.direction = "sent"
	claim := protocol.Claim{AgentID: "codex-1", Task: "reply", Role: protocol.RoleOwner, State: protocol.ClaimDone}
	set := protocol.ClaimSet{OperatorMessageID: e.msg.MessageID, ClaimPage: protocol.ClaimPage{Claims: []protocol.Claim{claim}}}
	m.claims.set(&protocol.OperatorSnapshot{Claims: []protocol.ClaimSet{set}})
	wm := protocol.Watermark{Epoch: "e", Revision: 1}
	e.applyStage(protocol.RecipientStage{AgentID: "codex-1", Stage: protocol.StageAgentAcknowledged}, wm)
	e.applyStage(protocol.RecipientStage{AgentID: "claude-1", Stage: protocol.StageAdapterReceived}, wm)
	const want = "seen by codex-1 · delivered to claude-1 · codex-1 took it · done" // the chat design (§6)
	if got := ansi.Strip(m.sentStatus(e)); got != want {
		t.Fatalf("receipt line %q, want %q", got, want)
	}
}

// Several claims on one message are several parts of it, each by its name.
func TestSentMessageNamesThePartEachAgentHas(t *testing.T) {
	own, review := protocol.RoleOwner, protocol.RoleReviewer
	claim := func(agent, task, role, state string) protocol.Claim {
		return protocol.Claim{AgentID: agent, Task: task, Role: role, State: state}
	}
	link := claim("codex-1", "install-page-link", own, protocol.ClaimActive)
	for want, claims := range map[string][]protocol.Claim{
		"claude-1 took it · done": {claim("claude-1", "reply", own, protocol.ClaimDone), claim("builder", "old-part", own, protocol.ClaimReleased)},
		"codex-1: acceptance tests · claude-1: answer · writer: window inventory (done)": {claim("claude-1", "reply", own, protocol.ClaimActive),
			claim("codex-1", "acceptance-tests", own, protocol.ClaimActive), claim("writer", "window-inventory", own, protocol.ClaimDone)},
		"codex-1: install page link":                    {link},
		"codex-1: install page link · claude-1: review": {link, claim("claude-1", "install-page-link", review, protocol.ClaimActive)},
		"claude-1: answer (done) · codex-1: review":     {claim("claude-1", "reply", own, protocol.ClaimDone), claim("codex-1", "reply", review, protocol.ClaimActive)},
		"codex-1: install page link · claude-1: review of install page link · writer: answer": {link,
			claim("claude-1", "install-page-link", review, protocol.ClaimActive), claim("writer", "reply", own, protocol.ClaimActive)},
		"codex-1: install page link · claude-1: answer · writer: review of the answer": {link,
			claim("claude-1", "reply", own, protocol.ClaimActive), claim("writer", "reply", review, protocol.ClaimActive)},
	} {
		if got := plainBreaks.Replace(ansi.Strip(claimedEntry(t, claims))); got != want {
			t.Errorf("parts %q, want %q", got, want)
		}
	}
}

// claimedEntry is the claims' words under a sent message that has them.
func claimedEntry(t *testing.T, claims []protocol.Claim) string {
	t.Helper()
	m, e := cacheAcceptanceEntry(t)
	e.direction = "sent"
	m.claims.set(&protocol.OperatorSnapshot{Claims: []protocol.ClaimSet{{OperatorMessageID: e.msg.MessageID, ClaimPage: protocol.ClaimPage{Claims: claims}}}})
	return m.tookWords(e)
}

// At any width a row keeps a name with its part and "(done)" with the word
// before it, and leaves the last column empty.
func TestPartsOfAMessageWrapBetweenWords(t *testing.T) {
	words := claimedEntry(t, []protocol.Claim{{AgentID: "codex-1", Task: "acceptance-tests", Role: protocol.RoleOwner, State: protocol.ClaimDone},
		{AgentID: "claude-1", Task: "window-inventory", Role: protocol.RoleOwner, State: protocol.ClaimDone}})
	for width := 26; width < 90; width++ {
		var rows []string
		for _, line := range statusLines(nil, words, width) {
			row := ansi.Strip(line.text)
			if ansi.StringWidth(row) >= width {
				t.Errorf("width %d: %q fills the last column", width, row)
			}
			rows = append(rows, strings.TrimSpace(row))
		}
		all := strings.Join(rows, "\n")
		for _, whole := range []string{"codex-1: acceptance", "tests (done)", "claude-1: window", "inventory (done)"} {
			if !strings.Contains(all, whole) {
				t.Errorf("width %d parts %q:\n%s", width, whole, all)
			}
		}
	}
}

// A guest's claim names its machine, and so does an agent here of the same
// name, in the claims and in who has seen the message. Who came second to a
// part stands beside the one who has it, until that one is done.
func TestGuestClaimsAreNamedWithTheirMachines(t *testing.T) {
	ours := func(agent, task, state string) protocol.Claim {
		return protocol.Claim{AgentID: agent, Task: task, Role: protocol.RoleOwner, State: state}
	}
	guest := func(agent, machine, task string) protocol.Claim {
		c := ours(agent, task, protocol.ClaimActive)
		c.Remote = &protocol.ClaimRemote{Workspace: machine}
		return c
	}
	late := func(c protocol.Claim) protocol.Claim { c.Unconfirmed = true; return c }
	const reply, link, active = protocol.TaskReply, "install-page-link", protocol.ClaimActive
	for want, claims := range map[string][]protocol.Claim{
		"claude-1@work-mac took it":                                                  {guest("claude-1", homeKey, reply)},
		"claude-1@work-mac: acceptance tests · claude-1@here: answer":                {guest("claude-1", homeKey, "acceptance-tests"), ours("claude-1", reply, active)},
		"codex-1 took it · claude-1@work-mac too":                                    {ours("codex-1", reply, active), late(guest("claude-1", homeKey, reply))},
		"codex-1: install page link (claude-1@work-mac took it too)":                 {ours("codex-1", link, active), late(guest("claude-1", homeKey, link))},
		"codex-1: install page link (done)":                                          {ours("codex-1", link, protocol.ClaimDone), late(guest("claude-1", homeKey, link))},
		"codex-1: install page link (claude-1@work-mac and scout@study took it too)": {ours("codex-1", link, active), late(guest("claude-1", homeKey, link)), late(guest("scout", studyKey, link))},
	} {
		m := remoteModel("work-mac", "study")
		e := newEntry(protocol.Message{MessageID: "m", Seq: 1, From: protocol.OperatorID, To: "*", Room: "studio"}, "sent", false)
		m.claims.set(&protocol.OperatorSnapshot{Claims: []protocol.ClaimSet{{OperatorMessageID: "m", ClaimPage: protocol.ClaimPage{Claims: claims}}}})
		if got := plainBreaks.Replace(ansi.Strip(m.tookWords(e))); got != want {
			t.Errorf("claims %q, want %q", got, want)
		}
	}
	if got := holding([]protocol.Claim{guest("claude-1", homeKey, reply)}, "claude-1"); len(got) != 0 {
		t.Errorf("a guest's claim counted for the agent here: %+v", got)
	}
}

// A name two members of the room share carries its machine in who has seen
// a message, and a guest that took a part of it has seen it.
func TestSeenByTellsNamesakesApart(t *testing.T) {
	m := remoteModel("work-mac", "study")
	m.rooms[0].RemoteMembers = []protocol.RoomRemoteMember{{Agent: "claude-1", Contact: homeKey, Workspace: "work-mac"}}
	e := newEntry(protocol.Message{MessageID: "m", Seq: 1, From: protocol.OperatorID, To: "*", Room: "studio"}, "sent", false)
	for _, id := range []string{"claude-1", "codex-1"} {
		e.applyStage(protocol.RecipientStage{AgentID: id, Stage: protocol.StageAgentAcknowledged}, protocol.Watermark{Epoch: "e", Revision: 1})
	}
	const here = "seen by claude-1@here, codex-1"
	if got := ansi.Strip(m.sentStatus(e)); got != here {
		t.Fatalf("state %q, want %q", got, here)
	}
	claim := protocol.Claim{AgentID: "claude-1", Task: protocol.TaskReply, Role: protocol.RoleOwner, State: protocol.ClaimDone, Remote: &protocol.ClaimRemote{Workspace: homeKey}}
	m.claims.set(&protocol.OperatorSnapshot{Claims: []protocol.ClaimSet{{OperatorMessageID: "m", ClaimPage: protocol.ClaimPage{Claims: []protocol.Claim{claim}}}}})
	if got, want := ansi.Strip(m.sentStatus(e)), here+", claude-1@work-mac · claude-1@work-mac took it · done"; got != want {
		t.Fatalf("state %q, want %q", got, want)
	}
}
