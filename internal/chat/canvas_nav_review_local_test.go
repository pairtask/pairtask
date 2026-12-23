package chat_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/pairtask/pairtask/internal/chat"
	"github.com/pairtask/pairtask/internal/protocol"
)

// A real chat model with the signed-space roster and authenticated broker
// snapshot shapes that the approved Canvas uses, including two owners,
// an ended direct pairing and independent direct/space agent directories.
func canvasNavChat(t *testing.T, width int, localAgents []string) *chatHarness {
	t.Helper()
	caps := append(slices.Clone(protocol.SessionCapabilities), protocol.CapabilitySpaceTabs)
	h := newChatHarnessWith(t, chat.DefaultBounds(), caps, func(o *chat.Options) { o.Sidebar = true })
	h.input(tea.WindowSizeMsg{Width: width, Height: 40})
	var agents []protocol.AgentPresence
	for _, id := range localAgents {
		agents = append(agents, protocol.AgentPresence{AgentID: id, ProtocolVersion: protocol.Version})
	}
	h.reply(h.take(protocol.TypeOperatorSnapshot), protocol.Message{Type: protocol.TypeOperatorSnapshot, Snapshot: &protocol.OperatorSnapshot{
		Watermark: protocol.Watermark{Epoch: "epoch", Revision: 1}, Agents: agents, AgentsTotal: len(agents), Rooms: []protocol.RoomInfo{{ID: "pairtask-dev"}, {ID: "wormo-dev"}}, RoomsTotal: 2,
	}})
	h.reply(h.take(protocol.TypeOperatorReceive), chatInbox())
	h.reply(h.take(protocol.TypeOperatorHistory), chatHistory())
	h.reply(h.take(protocol.TypeOperatorSpace), protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	loadCanvasNavContacts(h)
	return h
}
func loadCanvasNavContacts(h *chatHarness) {
	t := h.t
	t.Helper()
	direct := contactChatRow(bobKey, "bob-sandbox", true)
	direct.State = "connected"
	spaceOnly := spaceContact(carolKey, "carol-mac", true)
	spaceOnly.State = "connected"
	ended := contactChatRow(daveKey, "dave-laptop", false)
	now := time.Now()
	ended.UnpairedAt = &now
	ended.State = "unpaired"
	ended.UnpairedBy = "you"
	snapshot := contactChatReply(direct, spaceOnly, ended)
	snapshot.PairingResult.SelfIdentity = selfKey
	snapshot.PairingResult.SelfName = "sandbox"
	v2Command(h, "/pair status")
	h.reply(pairingChatRequest(h, "status"), snapshot)
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(chatKey(tea.KeyEscape, 0))
	updateSpaceTab(h, "active", 1)
	h.reply(h.take(protocol.TypeOperatorSpace), canvasNavRoster())
	for range 2 {
		req := h.take(protocol.TypeOperatorContact)
		directory := []string{"claude-remote"}
		if req.ContactKey == carolKey {
			directory = []string{"codex-space"}
		}
		h.reply(req, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactOp: protocol.ContactOpList, ContactKey: req.ContactKey, ContactPage: &protocol.ContactMessagePage{Contact: req.ContactKey, Directory: directory}})
	}
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(chatKey('1', tea.ModAlt))
	h.await(func() bool { return h.m.State().SelectedAll })
}
func canvasNavRoster() protocol.Message {
	return protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{StatusKnown: true, People: []protocol.SpacePerson{
		{Name: "Me", Workspaces: []protocol.SpaceWorkspace{spaceSelf}},
		{Name: "Bob", Workspaces: []protocol.SpaceWorkspace{{Workspace: bobKey, Name: "bob-sandbox", Online: true, Agents: []protocol.SpaceAgent{{Name: "claude-remote"}}}}},
		{Name: "Carol", Workspaces: []protocol.SpaceWorkspace{{Workspace: carolKey, Name: "carol-mac", Online: true, Agents: []protocol.SpaceAgent{{Name: "codex-space"}}}}},
	}}}
}
func canvasSidebar(h *chatHarness) string {
	var lines []string
	for _, line := range screenLines(h) {
		left, _, found := strings.Cut(line, "│")
		if found {
			lines = append(lines, strings.TrimRight(left, " "))
		}
	}
	return strings.Join(lines, "\n")
}
func canvasOrdered(t *testing.T, text string, labels ...string) {
	t.Helper()
	original := text
	for _, label := range labels {
		at := strings.Index(text, label)
		if at < 0 {
			t.Fatalf("nav lacks ordered label %q:\n%s", label, original)
		}
		text = text[at+len(label):]
	}
}
func TestCanvasNavWideGroupsAndSpaceOwners(t *testing.T) {
	h := canvasNavChat(t, 160, []string{"claude-1", "codex-1"})
	side := canvasSidebar(h)
	// The chat design (§2): sections in sentence case, each machine once,
	// the unconnected ones folded, no agents under machines.
	canvasOrdered(t, side, "All", "Rooms", "pairtask-dev", "wormo-dev", "Agents", "claude-1", "codex-1", "Machines", "bob-sandbox", "Bob", "carol-mac", "Carol", "1 not connected", "Spaces", "Engineering")
	for _, bad := range []string{"ROOMS", "THIS MACHINE", "DIRECT PEERS", "claude-remote", "codex-space", "dave-laptop", "+ bob-sandbox, above", "· 2222", "· 3333"} {
		if strings.Contains(side, bad) {
			t.Fatalf("old machine grouping or hash suffix %q remains:\n%s", bad, side)
		}
	}
}
func TestCanvasNavNarrowWrapsOnlyTopLevelItems(t *testing.T) {
	ids := []string{"claude-1", "codex-1", "local-builder-long", "local-reviewer-long", "local-tester-long", "local-writer-long", "local-designer-long", "local-analyst-long", "local-dev-long", "local-docs-long", "local-ci-long", "local-release-long", "local-ops-long", "local-research-long", "local-checks-long", "local-final-long"}
	h := canvasNavChat(t, 90, ids)
	h.input(tea.WindowSizeMsg{Width: 90, Height: 60})
	// Narrow (§8): no strip; the top line points to Go to, which lists
	// every place in the sidebar's order.
	frame := strings.Join(screenLines(h), "\n")
	v3Contains(t, frame, "Ctrl+G go to")
	if regexp.MustCompile(`\b1 All\b`).MatchString(frame) {
		t.Fatalf("narrow frame still has the strip:\n%s", frame)
	}
	all := canvasGoTo(h)
	canvasOrdered(t, all, "All", "pairtask-dev", "wormo-dev", "claude-1", "codex-1", "bob-sandbox", "claude-remote", "dave-laptop", "carol-mac", "codex-space", "Engineering")
	for _, id := range ids {
		v3Contains(t, all, id)
	}
	for _, bad := range []string{"(unpaired)", "· 2222", "· 4444"} {
		if strings.Contains(all, bad) {
			t.Fatalf("Go to included %q:\n%s", bad, all)
		}
	}
}
