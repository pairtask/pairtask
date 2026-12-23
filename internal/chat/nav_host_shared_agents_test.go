package chat_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/protocol"
)

// spaceChatSharing is spaceChat with each paired machine's directory: the
// agents it shares with this machine over its pairing.
func spaceChatSharing(t *testing.T, contacts []protocol.PairingContactView, machines []protocol.SpaceWorkspace, shares map[string][]string) *chatHarness {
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
	for range contacts {
		req := h.take(protocol.TypeOperatorContact)
		h.reply(req, protocol.Message{Type: protocol.TypeOperatorContactResult, ContactOp: protocol.ContactOpList, ContactKey: req.ContactKey,
			ContactPage: &protocol.ContactMessagePage{Contact: req.ContactKey, Directory: shares[req.ContactKey]}})
	}
	h.await(func() bool { return h.m.State().InFlight == 0 })
	h.input(tea.WindowSizeMsg{Width: 160, Height: 40})
	h.input(chatKey('b', tea.ModCtrl))
	return h
}

// agentsUnder is the agent rows Go to lists right after a host, each
// with that host at its right (the chat design, §3).
func agentsUnder(t *testing.T, h *chatHarness, host string) string {
	t.Helper()
	h.input(chatKey('g', tea.ModCtrl))
	var rows []string
	for _, line := range strings.Split(canvasSidebar(h), "\n") {
		if strings.HasPrefix(line, "      ") && len(rows) > 0 { // what didn't fit beside the name
			rows[len(rows)-1] += " " + strings.TrimSpace(line)
			continue
		}
		rows = append(rows, line)
	}
	list := strings.Join(rows, "\n")
	h.input(chatKey(tea.KeyEscape, 0))
	_, after, found := strings.Cut(list, " "+host)
	if !found {
		t.Fatalf("no host %q:\n%s", host, list)
	}
	var agents []string
	for _, line := range strings.Split(after, "\n")[1:] {
		if !strings.HasSuffix(strings.TrimSpace(line), host) {
			break
		}
		agents = append(agents, line)
	}
	return strings.Join(agents, "\n")
}

// A machine reached through a team space shows the agents it shares over
// its pairing, not only those it advertises in the space: a Desktop node
// lists none in the space, and its shared agents were invisible.
func TestNavShowsASpaceHostsSharedAgents(t *testing.T) {
	contacts := []protocol.PairingContactView{spaceContact(bobKey, "home-desktop", true)}
	machines := []protocol.SpaceWorkspace{{Workspace: bobKey, Name: "home-desktop", Online: true}}
	h := spaceChatSharing(t, contacts, machines, map[string][]string{bobKey: {"claude-code", "codex"}})
	under := agentsUnder(t, h, "home-desktop")
	for _, agent := range []string{"claude-code", "codex"} {
		if !strings.Contains(under, agent) {
			t.Errorf("shared agent %s isn't listed under its machine:\n%s", agent, under)
		}
	}
}

// An agent both advertised in the space and shared over the pairing is
// listed once.
func TestNavListsAnAdvertisedAndSharedAgentOnce(t *testing.T) {
	contacts := []protocol.PairingContactView{spaceContact(bobKey, "bob-sandbox", true)}
	machines := []protocol.SpaceWorkspace{{Workspace: bobKey, Name: "bob-sandbox", Online: true, Agents: []protocol.SpaceAgent{{Name: "builder"}}}}
	h := spaceChatSharing(t, contacts, machines, map[string][]string{bobKey: {"builder", "tester"}})
	under := agentsUnder(t, h, "bob-sandbox")
	if n := strings.Count(under, "builder"); n != 1 {
		t.Errorf("builder is listed %d times:\n%s", n, under)
	}
	if !strings.Contains(under, "tester") {
		t.Errorf("the shared, unadvertised agent is missing:\n%s", under)
	}
}

// A machine the roster lists that isn't paired here shows only what it
// advertises: nothing is shared with this machine yet.
func TestNavShowsNoSharedAgentsForAnUnpairedHost(t *testing.T) {
	machines := []protocol.SpaceWorkspace{{Workspace: carolKey, Name: "carol-mac", Agents: []protocol.SpaceAgent{{Name: "reviewer"}}}}
	h := spaceChatSharing(t, nil, machines, nil)
	under := agentsUnder(t, h, "carol-mac")
	if !strings.Contains(under, "reviewer") || strings.Count(under, "\n") != 0 {
		t.Errorf("an unpaired host's agents:\n%s", under)
	}
}
