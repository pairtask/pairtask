package chat_test

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

func statsAnswer() *protocol.Stats {
	until := time.Now().UTC()
	ago := func(d time.Duration) *time.Time { at := until.Add(-d); return &at }
	agent := func(id string) protocol.StatsParty { return protocol.StatsParty{Kind: protocol.PartyAgent, ID: id} }
	there := func(id, key string) protocol.StatsParty {
		return protocol.StatsParty{Kind: protocol.PartyAgent, ID: id, Contact: "sha256:" + strings.Repeat(key, 64), Label: "laptop"}
	}
	return &protocol.Stats{Since: until.Add(-protocol.StatsWindow), Until: until,
		Routes: []protocol.StatsRoute{
			{From: agent("alpha"), To: agent("beta"), Messages: 1048},
			{From: agent("alpha"), To: protocol.StatsParty{Kind: protocol.PartyRoom, ID: "dev"}, Messages: 26},
			{From: protocol.StatsParty{Kind: protocol.PartyOperator}, To: there("helper", "a"), Messages: 4},
			{From: there("helper", "b"), To: protocol.StatsParty{Kind: protocol.PartyOperator}, Messages: 3},
		}, RoutesTotal: 9,
		Inboxes: []protocol.StatsInbox{{AgentID: "alpha", Pending: 32, OldestAt: ago(134 * time.Minute)}, {AgentID: "beta"}}, InboxesTotal: 2, InboxesFull: 1, InboxLimit: 32,
		Outbox:   protocol.StatsOutbox{Queued: 7, OldestAt: ago(18 * time.Minute)},
		Accepted: 1312, Acked: 487, Refused: 3,
		Agents: []protocol.StatsAgent{{AgentID: "alpha", Sent: 1074, Received: 176, Acked: 160, PayloadBytes: 247808}, {AgentID: "beta"}}, AgentsTotal: 2,
		OperatorSent: 11, PayloadBytes: 247808, Archived: 5}
}

func statsHarness(t *testing.T, capabilities []string) *chatHarness {
	t.Helper()
	h := newChatHarnessWith(t, chat.DefaultBounds(), capabilities, func(*chat.Options) {})
	h.input(tea.WindowSizeMsg{Width: 100, Height: 50})
	h.reply(h.take(protocol.TypeOperatorSnapshot), protocol.Message{Type: protocol.TypeOperatorSnapshot, Snapshot: &protocol.OperatorSnapshot{Watermark: protocol.Watermark{Epoch: "epoch", Revision: 1}}})
	inbox, history := h.take(protocol.TypeOperatorReceive), h.take(protocol.TypeOperatorHistory)
	h.reply(inbox, chatInbox())
	h.reply(history, chatHistory())
	h.await(func() bool { return h.m.State().InFlight == 0 })
	return h
}

func statsRow(t *testing.T, view string, words ...string) {
	t.Helper()
	for _, row := range strings.Split(view, "\n") {
		if strings.Join(strings.Fields(row), " ") == strings.Join(words, " ") {
			return
		}
	}
	t.Errorf("no row %q in:\n%s", words, view)
}

func TestStatsScreen(t *testing.T) {
	h := statsHarness(t, protocol.SessionCapabilities)
	v2Command(h, "/stats")
	v3Contains(t, ansi.Strip(h.m.View().Content), "counting…")
	h.reply(h.take(protocol.TypeOperatorStats), protocol.Message{Type: protocol.TypeOperatorStatsResult, Stats: statsAnswer()})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	view := ansi.Strip(h.m.View().Content)
	statsRow(t, view, "alpha", "→", "beta", "1,048")
	statsRow(t, view, "alpha", "→", "#dev", "26")
	statsRow(t, view, "+5", "more")
	statsRow(t, view, "INBOXES", "NOW", "·", "1", "full")
	statsRow(t, view, "alpha", "32", "/", "32", "2h", "14m")
	statsRow(t, view, "Paired", "outbox", "7", "queued", "·", "oldest", "18m")
	statsRow(t, view, "1,312", "accepted", "·", "487", "deliveries", "acked", "·", "3", "paired", "sends", "refused")
	statsRow(t, view, "alpha", "1,074", "176", "160", "242", "KiB")
	statsRow(t, view, "you", "11", "—", "—", "—")
	v3Contains(t, view, "5 archived since, not counted")
	if routes := view[strings.Index(view, "TOP ROUTES"):strings.Index(view, "INBOXES NOW")]; !strings.Contains(routes, "helper@laptop (aaaa)") || !strings.Contains(routes, "helper@laptop (bbbb)") {
		t.Errorf("two machines called laptop read as one:\n%s", routes)
	}
	if strings.Index(view, "TOP ROUTES") > strings.Index(view, "INBOXES NOW") {
		t.Error("top routes come first")
	}
}

func TestStatsNeedsABrokerThatCounts(t *testing.T) {
	var older []string
	for _, c := range protocol.SessionCapabilities {
		if c != protocol.CapabilityStats {
			older = append(older, c)
		}
	}
	h := statsHarness(t, older)
	v2Command(h, "/stats")
	v3Contains(t, h.m.State().Hint+ansi.Strip(h.m.View().Content), "needs a newer pairtask")
	chatEqual(t, "requests", h.m.State().InFlight, 0)
}

// An answer that comes after Esc doesn't open the screen again, and a
// refusal says why instead of leaving it counting.
func TestStatsLateOrRefusedAnswer(t *testing.T) {
	h := statsHarness(t, protocol.SessionCapabilities)
	v2Command(h, "/stats")
	req := h.take(protocol.TypeOperatorStats)
	h.input(chatKey(tea.KeyEscape, 0))
	h.reply(req, protocol.Message{Type: protocol.TypeOperatorStatsResult, Stats: statsAnswer()})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	if strings.Contains(ansi.Strip(h.m.View().Content), "TOP ROUTES") {
		t.Error("a closed screen came back")
	}
	v2Command(h, "/stats")
	h.reply(h.take(protocol.TypeOperatorStats), protocol.Message{Type: protocol.TypeError, Code: protocol.ErrInternal, Detail: "operator audit unavailable"})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	view := ansi.Strip(h.m.View().Content)
	v3Contains(t, view, "no stats: ")
	if strings.Contains(view, "counting…") {
		t.Error("a refused request still counts")
	}
}

func TestStatsErrorFromClosedPanelDoesNotCloseNewPanel(t *testing.T) {
	h := statsHarness(t, protocol.SessionCapabilities)
	v2Command(h, "/stats")
	old := h.take(protocol.TypeOperatorStats)
	h.input(chatKey(tea.KeyEscape, 0))
	v2Command(h, "/stats")
	fresh := h.take(protocol.TypeOperatorStats)
	h.reply(old, protocol.Message{Type: protocol.TypeError, Code: protocol.ErrInternal, Detail: "old request timed out"})
	h.await(func() bool { return h.m.State().InFlight == 1 })
	v3Contains(t, ansi.Strip(h.m.View().Content), "counting…")
	h.reply(fresh, protocol.Message{Type: protocol.TypeOperatorStatsResult, Stats: statsAnswer()})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v3Contains(t, ansi.Strip(h.m.View().Content), "TOP ROUTES")
}

// Names that differ only at the end stay whole, in every section, and a
// long route keeps its count.
func TestStatsKeepsLongNamesWhole(t *testing.T) {
	h := statsHarness(t, protocol.SessionCapabilities)
	h.input(tea.WindowSizeMsg{Width: 70, Height: 60})
	v2Command(h, "/stats")
	data := statsAnswer()
	first, second := "pairtask-workspace-implementation-agent-a", "pairtask-workspace-implementation-agent-b"
	data.Agents[0].AgentID, data.Agents[1].AgentID = first, second
	data.Inboxes[0].AgentID, data.Inboxes[1].AgentID = first, second
	data.Routes[0].From.ID, data.Routes[0].To.ID = first, second
	h.reply(h.take(protocol.TypeOperatorStats), protocol.Message{Type: protocol.TypeOperatorStatsResult, Stats: data})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	view := ansi.Strip(h.m.View().Content)
	for _, id := range []string{first, second} {
		chatEqual(t, "times shown "+id, strings.Count(view, id), 3)
	}
	statsRow(t, view, "1,048")
	statsRow(t, view, "32", "/", "32", "2h", "14m")
}
