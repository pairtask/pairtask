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
	if state.InFlight != 0 || state.Queued != 0 || state.Draft != draft {
		t.Fatalf("the other machine's key was treated as this tab's title: requests=%d, queued=%d, draft=%q, status=%q",
			state.InFlight, state.Queued, state.Draft, state.Status)
	}
}

func TestMachineAliasesUnlistedFullKeyNeverFallsThroughToAName(t *testing.T) {
	first, second := aliasContacts()
	first.LocalName = second.IdentityKey

	for _, command := range machineAliasCommands() {
		t.Run(command.name, func(t *testing.T) {
			h := contactChatHarness(t, first)
			v2Command(h, command.line(second.IdentityKey))
			state := h.m.State()
			if state.InFlight != 0 || state.Queued != 0 || strings.Contains(state.Status, "unpair confirm ") {
				t.Fatalf("unlisted full key selected the contact with that display name: requests=%d, queued=%d, status=%q",
					state.InFlight, state.Queued, state.Status)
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
