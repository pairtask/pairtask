package chat_test

import (
	"fmt"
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
	return strings.Contains(text, "ambiguous") || strings.Contains(text, "several paired workspaces") ||
		strings.Contains(text, "names more than one") ||
		strings.Contains(text, "names 2 paired workspaces")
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

func requireAliasCommandTarget(t *testing.T, h *chatHarness, command machineAliasCommand, name, key string) {
	t.Helper()
	v2Command(h, command.line(name))
	state := h.m.State()
	if command.requestType == "" {
		token := strings.TrimPrefix(key, "sha256:")[:8]
		if state.InFlight != 0 || state.Queued != 0 || !strings.Contains(state.Status, "confirm "+token) {
			t.Fatalf("expected a confirmation preview bound to %s, got %q", key, state.Status)
		}
		return
	}
	if state.InFlight != 1 {
		t.Fatalf("expected a single request to %s, got %d: %q", key, state.InFlight, state.Status)
	}
	msg := h.take(command.requestType)
	if got := command.target(msg); got != key {
		t.Fatalf("request targeted %s, want %s", got, key)
	}
}

func TestMachineAliasesFullKeyWinsOverAnotherContactsName(t *testing.T) {
	first, shadow := aliasContacts()
	shadow.LocalName = first.IdentityKey
	for _, command := range machineAliasCommands() {
		t.Run(command.name, func(t *testing.T) {
			h := contactChatHarness(t, shadow, first)
			requireAliasCommandTarget(t, h, command, first.IdentityKey, first.IdentityKey)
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
			t.Run(fmt.Sprintf("%s/%s", command.name, name), func(t *testing.T) {
				h := contactChatHarness(t, first, second)
				requireAliasCommandTarget(t, h, command, name, first.IdentityKey)
			})
		}
	}

	t.Run("two names on one contact count once", func(t *testing.T) {
		first.MachineName = first.GivenName
		h := contactChatHarness(t, first, second)
		requireAliasCommandTarget(t, h, machineAliasCommands()[0], first.GivenName, first.IdentityKey)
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
	if state.InFlight != 0 || state.Queued != 0 || state.Draft != draft || !machineAliasAmbiguous(state.Status+" "+state.Hint) {
		t.Fatalf("ambiguous qualified tag must leave the draft unsent: status=%q, hint=%q, draft=%q, requests=%d", state.Status, state.Hint, state.Draft, state.InFlight)
	}
}
