package chat_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Use actual additive wire fields; before the fix the decoder discards
// them and the screen treats every advertised agent as reachable.
func explicitlyMarkedSpaceAgents(t *testing.T) []protocol.SpaceAgent {
	t.Helper()
	var out []protocol.SpaceAgent
	if err := json.Unmarshal([]byte(`[
 {"name":"shared","reach":"yes"},
 {"name":"unshared","reach":"no","why":"not_shared"},
 {"name":"unverified","reach":"unknown"},
 {"name":"legacy"}
 ]`), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func sharingMarkedSpaceChat(t *testing.T) *chatHarness {
	t.Helper()
	return spaceChat(t, []protocol.PairingContactView{spaceContact(bobKey, "bob-sandbox", true)},
		[]protocol.SpaceWorkspace{{Workspace: bobKey, Name: "bob-sandbox", Online: true, Agents: explicitlyMarkedSpaceAgents(t)}}, nil)
}

func TestSpacePickerDoesNotOfferExplicitlyUnsharedOrUnverifiedAgents(t *testing.T) {
	h := sharingMarkedSpaceChat(t)
	picks := requirePicks(t, h, "shared@bob-sandbox", "legacy@bob-sandbox", "operator@bob-sandbox")
	for _, name := range []string{"unshared@bob-sandbox", "unverified@bob-sandbox"} {
		if slices.Contains(picks, name) {
			t.Errorf("agent without confirmed sharing offered as reachable: %q", name)
		}
	}
}

func TestSpaceTypedSendToUnverifiedOrUnsharedAgentIsRefusedBeforeSealing(t *testing.T) {
	for _, name := range []string{"unshared", "unverified"} {
		t.Run(name, func(t *testing.T) {
			h := sharingMarkedSpaceChat(t)
			draft := "@" + name + "@bob-sandbox hello"
			v2Type(h, draft)
			if h.m.State().Audience.Error == "" {
				t.Error("no reachability warning before send")
			}
			h.input(chatKey(tea.KeyEnter, 0))
			chatEqual(t, "no contact send issued", h.m.State().InFlight, 0)
			chatEqual(t, "draft kept", h.m.State().Draft, draft)
		})
	}
}

func TestSpaceAgentsPanelNamesUnsharedAndUnverifiedReasons(t *testing.T) {
	h := sharingMarkedSpaceChat(t)
	v2Command(h, "/agents")
	screen := ansi.Strip(h.m.View().Content)
	for _, text := range []string{"unshared", "not shared", "unverified", "sharing not confirmed"} {
		if !strings.Contains(strings.ToLower(screen), strings.ToLower(text)) {
			t.Errorf("missing %q from /agents screen", text)
		}
	}
}
