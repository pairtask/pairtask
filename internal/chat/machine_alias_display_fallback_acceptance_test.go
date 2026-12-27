package chat_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestMachineAliasesPairedTabRefusesDisplayFallbackCollision(t *testing.T) {
	for _, test := range []struct {
		name, destination, title string
	}{
		{name: "short-key-fallback", title: strings.Repeat("a", 12)},
		{name: "address-fallback", destination: "studio:7445", title: "studio"},
	} {
		t.Run(test.name, func(t *testing.T) {
			h, _ := pairedMentionsChat(t, true)
			first, second := aliasContacts()
			first.Name, first.Destination = "", test.destination
			second.LocalName = test.title
			remoteRefreshContacts(h, first, second)
			draft := "@remote-a@" + test.title + " hello"
			setDraft(h, draft)
			h.input(chatKey(tea.KeyEnter, 0))

			state := h.m.State()
			if state.InFlight != 0 || state.Queued != 0 || state.Draft != draft || !machineAliasAmbiguous(state.Status+" "+state.Hint) {
				t.Fatalf("ambiguous shown name must leave the draft unsent: requests=%d, queued=%d, draft=%q, status=%q",
					state.InFlight, state.Queued, state.Draft, state.Status)
			}
		})
	}
}
