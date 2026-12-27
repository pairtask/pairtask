package chat_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestMachineAliasesPairedTabUsesFullKeyBeforeItsDisplayTitle(t *testing.T) {
	other := "sha256:" + strings.Repeat("b", 64)
	h, _ := pairedMentionsChatNamed(t, true, other)
	draft := "@remote-a@" + other + " hello"
	setDraft(h, draft)
	h.input(chatKey(tea.KeyEnter, 0))

	state := h.m.State()
	chatEqual(t, "the other machine's key dispatches no request", state.InFlight, 0)
	chatEqual(t, "the other machine's key queues no request", state.Queued, 0)
	chatEqual(t, "the other machine's key preserves the draft", state.Draft, draft)
}

func TestMachineAliasesUnlistedFullKeyNeverFallsThroughToAName(t *testing.T) {
	first, second := aliasContacts()
	first.LocalName = second.IdentityKey

	for _, command := range machineAliasCommands() {
		t.Run(command.name, func(t *testing.T) {
			h := contactChatHarness(t, first)
			v2Command(h, command.line(second.IdentityKey))
			state := h.m.State()
			chatEqual(t, "unlisted key dispatches no request", state.InFlight, 0)
			chatEqual(t, "unlisted key queues no request", state.Queued, 0)
			if strings.Contains(state.Status, "unpair confirm ") {
				t.Fatalf("unlisted key opened an unpair preview: %q", state.Status)
			}
		})
	}

	t.Run("square-tag", func(t *testing.T) {
		h, _ := remoteAddressSquare(t)
		remoteAddressContacts(h, first)
		got := remoteAddressHeld(t, h, "@reviewer@"+second.IdentityKey+" hello")
		v3Contains(t, got, "unknown workspace")
	})
}
