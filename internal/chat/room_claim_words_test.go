package chat

import (
	"testing"

	"github.com/pairtask/pairtask/internal/protocol"
)

// A room at another machine words its claims as a room here does, and
// never names who the host keeps to itself.
func TestClaimsInAnotherMachinesRoom(t *testing.T) {
	const reply, owner, active, done = protocol.TaskReply, protocol.RoleOwner, protocol.ClaimActive, protocol.ClaimDone
	theirs := func(task, agent, state string) protocol.Claim {
		return protocol.Claim{Task: task, Role: owner, AgentID: agent, State: state, Remote: &protocol.ClaimRemote{}}
	}
	ours := protocol.Claim{Task: reply, Role: owner, AgentID: "claude-1", State: active}
	second, pending := ours, ours
	second.Unconfirmed, pending.Pending = true, true
	finished := pending
	finished.State = done
	late := second
	late.State = done
	audited := late
	audited.Task = "audit"
	for name, tc := range map[string]struct {
		claims []protocol.Claim
		hidden int
		want   string
	}{
		"theirs":                {[]protocol.Claim{theirs(reply, "codex-1", active)}, 0, "codex-1@alex-mac took it"},
		"ours":                  {[]protocol.Claim{ours}, 0, "claude-1@here took it"},
		"not answered yet":      {[]protocol.Claim{pending}, 0, "claude-1@here: answer (not confirmed by alex-mac)"},
		"ours second":           {[]protocol.Claim{second, theirs(reply, "claude-1", active)}, 0, "claude-1@alex-mac took it · claude-1@here too"},
		"claimed while offline": {[]protocol.Claim{pending, theirs(reply, "codex-1", active)}, 0, "codex-1@alex-mac took it · claude-1@here: answer (not confirmed by alex-mac)"},
		"unnamed":               {[]protocol.Claim{theirs(reply, "", active)}, 0, "another agent took it"},
		"done, not answered":    {[]protocol.Claim{finished}, 0, "claude-1@here: answer (done, not confirmed by alex-mac)"},
		"done, second":          {[]protocol.Claim{late, theirs(reply, "worker", active)}, 0, "worker@alex-mac took it · claude-1@here: answer (done)"},
		"done, second, part":    {[]protocol.Claim{audited, theirs("audit", "worker", active)}, 0, "worker@alex-mac: audit · claude-1@here: audit (done)"},
		"done, nobody has it":   {[]protocol.Claim{late}, 0, "claude-1@here: answer (done)"},
		"unnamed, ours second":  {[]protocol.Claim{second, theirs(reply, "", active)}, 0, "another agent took it · claude-1@here too"},
		"several counted":       {nil, 2, "2 parts taken"},
		"parts":                 {[]protocol.Claim{ours, theirs("window-inventory", "codex-1", done)}, 2, "claude-1@here: answer · codex-1@alex-mac: window inventory (done) · 2 more parts taken"},
		"only counted":          {nil, 1, "1 part taken"},
	} {
		v := protocol.ContactMessageView{Room: "docs", MessageClaims: &protocol.MessageClaims{Claims: tc.claims, Hidden: tc.hidden}}
		if got := plainBreaks.Replace(roomClaimWords(contactSides{ws: "alex-mac"}, v)); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
