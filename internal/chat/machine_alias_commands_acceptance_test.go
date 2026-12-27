package chat_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/pairtask/pairtask/internal/protocol"
)

type machineAliasCommand struct {
	name        string
	line        func(string) string
	requestType string
	target      func(protocol.Message) string
}

func machineAliasCommands() []machineAliasCommand {
	return []machineAliasCommand{
		{
			name:        "review",
			line:        func(name string) string { return remotePinnedCommand("@reviewer@"+name, 40) },
			requestType: protocol.TypeOperatorContact,
			target:      func(msg protocol.Message) string { return msg.ContactKey },
		},
		{
			name:        "repair-invite",
			line:        func(name string) string { return "/pair invite --repair " + name },
			requestType: protocol.TypeOperatorPairing,
			target:      func(msg protocol.Message) string { return msg.PairingRepair },
		},
		{
			name:        "repair-redeem",
			line:        func(name string) string { return "/pair redeem --repair " + name + " 123456@192.0.2.14:7445" },
			requestType: protocol.TypeOperatorPairing,
			target:      func(msg protocol.Message) string { return msg.PairingRepair },
		},
		{
			name:        "consent",
			line:        func(name string) string { return "/pair consent on " + name },
			requestType: protocol.TypeOperatorContact,
			target:      func(msg protocol.Message) string { return msg.ContactKey },
		},
		{
			name: "unpair-preview",
			line: func(name string) string { return "/pair unpair " + name },
		},
	}
}

func aliasContacts() (protocol.PairingContactView, protocol.PairingContactView) {
	first := contactChatRow("sha256:"+strings.Repeat("a", 64), "Office", true)
	second := contactChatRow("sha256:"+strings.Repeat("b", 64), "Annex", true)
	first.PairingEpoch, second.PairingEpoch = 5, 6
	return first, second
}

func machineAliasAmbiguous(text string) bool {
	text = strings.ToLower(text)
	for _, phrase := range []string{"ambiguous", "several paired workspaces", "names more than one", "names 2 paired workspaces"} {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

func TestMachineAliasesRefuseCrossKindCollision(t *testing.T) {
	first, second := aliasContacts()
	first.GivenName = "Workshop"
	second.LocalName, second.MachineName = "MyAnnex", "Workshop"

	t.Run("pairbook-and-signed", func(t *testing.T) {
		refuseMachineAliasCommands(t, first, second)
	})

	t.Run("pairbook-and-local", func(t *testing.T) {
		second.LocalName, second.MachineName = "Workshop", ""
		refuseMachineAliasCommands(t, first, second)
	})
}

func refuseMachineAliasCommands(t *testing.T, first, second protocol.PairingContactView) {
	t.Helper()
	for _, command := range machineAliasCommands() {
		t.Run(command.name, func(t *testing.T) {
			h := contactChatHarness(t, first, second)
			v2Command(h, command.line("Workshop"))
			state := h.m.State()
			if state.InFlight != 0 || state.Queued != 0 {
				t.Fatalf("ambiguous name dispatched a request: %q", state.Status)
			}
			if !machineAliasAmbiguous(state.Status) {
				t.Fatalf("ambiguous name needs a refusal that asks for a key, got %q", state.Status)
			}
		})
	}

	t.Run("square-tag", func(t *testing.T) {
		h, _ := remoteAddressSquare(t)
		remoteAddressContacts(h, first, second)
		text := remoteAddressHeld(t, h, "@reviewer@Workshop hello")
		if !machineAliasAmbiguous(text) {
			t.Fatalf("qualification must say the workspace name is ambiguous: %q", text)
		}
	})
}

func (command machineAliasCommand) requireTarget(h *chatHarness, name, key string) {
	h.t.Helper()
	v2Command(h, command.line(name))
	state := h.m.State()
	if command.requestType == "" {
		token := strings.TrimPrefix(key, "sha256:")[:8]
		chatEqual(h.t, "preview dispatches no request", state.InFlight, 0)
		chatEqual(h.t, "preview queues no request", state.Queued, 0)
		v3Contains(h.t, state.Status, "confirm "+token)
		return
	}
	chatEqual(h.t, "requests after "+state.Status, state.InFlight, 1)
	msg := h.take(command.requestType)
	chatEqual(h.t, "request contact key", command.target(msg), key)
}

func TestMachineAliasesFullKeyWinsOverAnotherContactsName(t *testing.T) {
	first, shadow := aliasContacts()
	shadow.LocalName = first.IdentityKey
	for _, command := range machineAliasCommands() {
		t.Run(command.name, func(t *testing.T) {
			h := contactChatHarness(t, shadow, first)
			command.requireTarget(h, first.IdentityKey, first.IdentityKey)
		})
	}

	t.Run("square-tag", func(t *testing.T) {
		h, _ := remoteAddressSquare(t)
		remoteAddressContacts(h, shadow, first)
		text := remoteAddressHeld(t, h, "@reviewer@"+first.IdentityKey+" hello")
		remoteAddressTabGuidance(t, text)
		v3Contains(t, text, "office")
	})
}

func TestMachineAliasesAcceptAllNamesOfOneContact(t *testing.T) {
	first, second := aliasContacts()
	first.LocalName, first.GivenName, first.MachineName = "MyOffice", "TeamOffice", "SignedOffice"
	names := []string{first.LocalName, first.GivenName, first.MachineName, first.Name}

	for _, command := range machineAliasCommands() {
		for _, name := range names {
			t.Run(command.name+"/"+name, func(t *testing.T) {
				h := contactChatHarness(t, first, second)
				command.requireTarget(h, name, first.IdentityKey)
			})
		}
	}

	t.Run("two names on one contact count once", func(t *testing.T) {
		first.MachineName = first.GivenName
		h := contactChatHarness(t, first, second)
		machineAliasCommands()[0].requireTarget(h, first.GivenName, first.IdentityKey)
	})
}
func TestMachineAliasesPairedTabMatchesTheSelectedKey(t *testing.T) {
	h, key := pairedMentionsChat(t, true)
	first, second := aliasContacts()
	first.LocalName, first.GivenName, first.MachineName = "MyOffice", "TeamOffice", "SignedOffice"
	remoteRefreshContacts(h, first, second)

	setDraft(h, "@remote-a@SignedOffice hello")
	h.input(chatKey(tea.KeyEnter, 0))
	if state := h.m.State(); state.InFlight != 1 {
		t.Fatalf("unique signed name should send to the selected workspace: %q", state.Status)
	}
	msg := h.take(protocol.TypeOperatorContact)
	chatEqual(t, "sends to the selected canonical key", msg.ContactKey, key)
	chatEqual(t, "sends to the tagged agent", strings.Join(msg.ContactTo, ","), "remote-a")
}

func TestMachineAliasesPairedTabRefusesAmbiguousQualification(t *testing.T) {
	h, _ := pairedMentionsChatNamed(t, true, "Workshop")
	first, second := aliasContacts()
	first.LocalName = "Workshop"
	second.GivenName = "Workshop"
	remoteRefreshContacts(h, first, second)

	const draft = "@remote-a@Workshop hello"
	setDraft(h, draft)
	h.input(chatKey(tea.KeyEnter, 0))
	state := h.m.State()
	chatEqual(t, "ambiguous qualification dispatches no request", state.InFlight, 0)
	chatEqual(t, "ambiguous qualification queues no request", state.Queued, 0)
	chatEqual(t, "ambiguous qualification preserves the draft", state.Draft, draft)
	if !machineAliasAmbiguous(state.Status + " " + state.Hint) {
		t.Fatalf("qualification does not report ambiguity: %q", state.Status+" "+state.Hint)
	}
}
