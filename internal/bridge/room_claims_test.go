package bridge

import (
	"strings"
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A refused claim says who has the part, also when that agent is on
// another machine or isn't named, and the count of unlisted parts stays.
func TestAClaimAnswerNamesHoldersOnOtherMachines(t *testing.T) {
	remote := func(agent, workspace string) protocol.Claim {
		return protocol.Claim{Task: "reply", Role: protocol.RoleOwner, State: protocol.ClaimActive, AgentID: agent, Remote: &protocol.ClaimRemote{Workspace: workspace}}
	}
	own := protocol.Claim{Task: "reply", Role: protocol.RoleOwner, State: protocol.ClaimActive, AgentID: "worker", Unconfirmed: true}
	page := protocol.ClaimPage{Claims: []protocol.Claim{remote("host-worker", "sha256:peer"), remote("", ""), own}, Total: 3, Hidden: 2}
	out, err := claimAnswer(protocol.Message{Type: protocol.TypeError, Code: protocol.ErrClaimConflict, ClaimPage: &page})
	if err == nil || out.Hidden != 2 {
		t.Fatalf("answer %+v, error %v", out, err)
	}
	for _, want := range []string{"host-worker@sha256:peer (owner, active)", "an agent you may not see (owner, active)", "worker (owner, active, came second)"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("no %q in %v", want, err)
		}
	}
}
