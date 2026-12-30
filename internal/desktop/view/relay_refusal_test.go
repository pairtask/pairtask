package view

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func refusedPeer(refusal string) protocol.PairingContactView {
	return protocol.PairingContactView{State: "unreachable", Summary: &protocol.PairingContactSummary{
		Sync: protocol.ContactSyncView{Dials: true, LastFailure: "unreachable", RelayRefusal: refusal, Failures: 1}}}
}

func TestAFullRelayIsNoUnreachableMachine(t *testing.T) {
	for refusal, want := range map[string][2]string{
		protocol.RelayFull:            {"The relay is full", "It has no free place right now, so this Mac can't reach studio. Messages wait and go out once a place is free."},
		protocol.RelaySpaceFull:       {"Your space is at its connection limit", "All of its places on the relay are in use. Messages wait and go out once one is free."},
		protocol.RelayWorkspaceFull:   {"This Mac is at its connection limit", "It has as many connections open as it can. Messages to studio go out once one closes."},
		protocol.RelayTooManyAttempts: {"Trying again soon", "This Mac tried to connect too often in a short time. It goes on by itself."},
		protocol.RelayNoReason:        {"Can't connect through the relay right now", "Messages wait and go out by themselves."},
		"from_the_future":             {"Can't connect through the relay right now", "Messages wait and go out by themselves."},
	} {
		c := refusedPeer(refusal)
		if got := stateOf(c, stateInputs{}); got.Text != want[0] || got.Dot != "behind" {
			t.Errorf("%s: state %+v", refusal, got)
		}
		card := linkCardFor(&c, "studio", Book{})
		if card.card.Title != want[0] || card.card.Text != want[1] {
			t.Errorf("%s: card %+v", refusal, card.card)
		}
		if len(card.actions) != 0 {
			t.Errorf("%s offers %d buttons; nobody has to act", refusal, len(card.actions))
		}
	}
}

func TestAnUnreachableMachineStaysOne(t *testing.T) {
	c := refusedPeer("")
	if got := stateOf(c, stateInputs{}); got.Text != "Not reachable" {
		t.Errorf("state %q", got.Text)
	}
	if card := linkCardFor(&c, "studio", Book{}); !strings.HasPrefix(card.card.Title, "Can't reach studio") || len(card.actions) == 0 {
		t.Errorf("card %+v", card)
	}
}
