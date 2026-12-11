package chat_test

import (
	"encoding/json"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/protocol"
)

// Decode the additive wire field, so the same fixture also compiles (and
// fails on behavior) on the old protocol.
func centralNameWire[T any](t *testing.T, v T, given string) T {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err = json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	raw["given_name"] = given
	data, err = json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	var out T
	if err = json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSpaceTabGivenNameIsSpaceSpecificAndLocalLabelWins(t *testing.T) {
	contacts := []protocol.PairingContactView{
		centralNameWire(t, spaceContact(twinAKey, "own-a", true), "Other-space-name"),
		centralNameWire(t, spaceContact(twinBKey, "own-b", true), "Other-space-b"),
	}
	contacts[1].LocalName = "My-local-label"
	machines := []protocol.SpaceWorkspace{
		centralNameWire(t, protocol.SpaceWorkspace{Workspace: twinAKey, Name: "own-a", Agents: []protocol.SpaceAgent{{Name: "a1"}}}, "Name-in-this-space"),
		centralNameWire(t, protocol.SpaceWorkspace{Workspace: twinBKey, Name: "own-b", Agents: []protocol.SpaceAgent{{Name: "b1"}}}, "Given-b"),
	}
	h := spaceChat(t, contacts, machines, nil)
	items := requirePicks(t, h, "a1@Name-in-this-space", "b1@My-local-label")
	for _, bad := range []string{"a1@Other-space-name", "b1@Other-space-b"} {
		if slices.Contains(items, bad) {
			t.Fatalf("a different space's name leaked into picker: %v", items)
		}
	}
	setDraft(h, "@a1@Name-in-this-space hello")
	h.input(chatKey(tea.KeyEnter, 0))
	req := takeSend(t, h)
	chatEqual(t, "given name addresses exact identity", req.ContactKey, twinAKey)
	chatEqual(t, "same agent", slices.Equal(req.ContactTo, []string{"a1"}), true)
}

func TestSpaceTabGivenNameClashesWithRawNormalizedNameSafely(t *testing.T) {
	contacts := []protocol.PairingContactView{spaceContact(twinAKey, "own-a", true), spaceContact(twinBKey, "Team Work", true)}
	machines := []protocol.SpaceWorkspace{
		centralNameWire(t, protocol.SpaceWorkspace{Workspace: twinAKey, Name: "own-a", Agents: []protocol.SpaceAgent{{Name: "builder"}}}, "Team-Work"),
		centralNameWire(t, protocol.SpaceWorkspace{Workspace: twinBKey, Name: "Team Work", Agents: []protocol.SpaceAgent{{Name: "builder"}}}, "Other"),
	}
	h := spaceChat(t, contacts, machines, nil)
	requirePicks(t, h, "builder@aaaa", "builder@Other")
	setDraft(h, "@builder@Team-Work ambiguous")
	v3Contains(t, h.m.State().Hint, "more than one machine")
	h.input(chatKey(tea.KeyEnter, 0))
	chatEqual(t, "ambiguous name never sends", h.m.State().InFlight, 0)
}

func TestSpaceTabPickedAddressStaysOnOriginalIdentityAcrossRename(t *testing.T) {
	contacts := []protocol.PairingContactView{spaceContact(twinAKey, "own-a", true), spaceContact(twinBKey, "own-b", true)}
	a := protocol.SpaceWorkspace{Workspace: twinAKey, Name: "own-a", Agents: []protocol.SpaceAgent{{Name: "builder"}}}
	b := protocol.SpaceWorkspace{Workspace: twinBKey, Name: "own-b", Agents: []protocol.SpaceAgent{{Name: "builder"}}}
	h := spaceChat(t, contacts, []protocol.SpaceWorkspace{centralNameWire(t, a, "Work"), centralNameWire(t, b, "Other")}, nil)
	v2Type(h, "@")
	pairedTabPick(t, h, "builder@Work")
	chatEqual(t, "picked label in draft", h.m.State().Draft, "@builder@Work ")
	// The server renames the two display names before the operator sends.
	updateSpaceTab(h, "active", 2)
	h.reply(h.take(protocol.TypeOperatorSpace), protocol.Message{Type: protocol.TypeOperatorSpaceResult, SpaceResult: &protocol.SpaceResult{StatusKnown: true, People: []protocol.SpacePerson{{Name: "Team", Role: "member", Workspaces: []protocol.SpaceWorkspace{spaceSelf, centralNameWire(t, a, "Moved"), centralNameWire(t, b, "Work")}}}}})
	h.await(func() bool { return h.m.State().InFlight == 0 })
	v2Type(h, "hello")
	h.input(chatKey(tea.KeyEnter, 0))
	req := takeSend(t, h)
	chatEqual(t, "picked key is pinned through send", req.ContactKey, twinAKey)
	chatEqual(t, "same agent", slices.Equal(req.ContactTo, []string{"builder"}), true)
}
