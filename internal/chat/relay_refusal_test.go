package chat

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

func failingContact(refusal string) protocol.PairingContactView {
	return protocol.PairingContactView{Confirmed: true, Dials: true, Summary: &protocol.PairingContactSummary{
		Sync: protocol.ContactSyncView{Dials: true, LastFailure: "unreachable", RelayRefusal: refusal, Failures: 2}}}
}

func TestPairStatusOfAFullRelay(t *testing.T) {
	full := standing(failingContact(protocol.RelaySpaceFull))
	if full.words != "last attempt failed: your space is at its connection limit (2 in a row)" {
		t.Errorf("reads %q", full.words)
	}
	down := standing(failingContact(""))
	if !strings.Contains(down.words, "unreachable") || !strings.Contains(down.words, "moved?") {
		t.Errorf("an unreachable machine reads %q", down.words)
	}
}

func TestCheckOfAFullRelayDoesntBlameTheMachine(t *testing.T) {
	if got := checkFailed(protocol.ContactSyncView{LastFailure: "unreachable", RelayRefusal: protocol.RelayFull}); got != " couldn't be checked: the relay is full" {
		t.Errorf("reads %q", got)
	}
	if got := checkFailed(protocol.ContactSyncView{LastFailure: "timeout"}); got != " didn't answer: timeout" {
		t.Errorf("reads %q", got)
	}
}
