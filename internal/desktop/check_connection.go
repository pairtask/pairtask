package desktop

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/pairtask/pairtask/internal/protocol"
)

// Check connection (Siamion, 2026-12-10): on the owner's click, ask one
// paired machine for a session now and say whether it answered, then read
// again what it shares and what review permissions this Mac grants it.
// Nothing is changed: no share, grant, route or pairing.

// checkBudget is how long a check waits for the session it asked for. A
// variable only so a test needn't wait out a session its fixture never has.
var checkBudget = 10 * time.Second

// CheckConnectionArgs names the paired machine to check.
type CheckConnectionArgs struct {
	Contact string `json:"contact" jsonschema:"The paired workspace's identity key or name"`
}

// CheckConnectionResult is what the check found. Reached: a session with
// it completed during the check. Problem says why not: a refusal here
// (paused, unpaired), its last failure, or that none finished in time.
type CheckConnectionResult struct {
	Contact      string                     `json:"contact"`
	Name         string                     `json:"name,omitempty"`
	CheckedAt    time.Time                  `json:"checked_at"`
	Reached      bool                       `json:"reached"`
	Live         bool                       `json:"live,omitempty"`
	Problem      string                     `json:"problem,omitempty"`
	LastSuccess  *time.Time                 `json:"last_success,omitempty"`
	Directory    []string                   `json:"directory,omitempty"`
	Shared       []string                   `json:"shared,omitempty"`
	ReviewGrants []protocol.ReviewGrantView `json:"review_grants"`
}

func (n *Node) checkConnection(ctx context.Context, args CheckConnectionArgs) (CheckConnectionResult, error) {
	c, err := n.contact(ctx, args.Contact)
	if err != nil {
		return CheckConnectionResult{}, err
	}
	p := n.requestSync(ctx, c.IdentityKey)
	out := CheckConnectionResult{Contact: c.IdentityKey, Name: contactName(c), CheckedAt: p.at.UTC()}
	conv, sync, err := n.awaitCheck(ctx, c, p)
	if err != nil {
		return out, err
	}
	_, out.Reached = p.outcome(sync)
	out.Live, out.LastSuccess = sync.Live, sync.LastSuccess
	out.Directory, out.Shared = conv.Directory, conv.Shared
	if !out.Reached {
		out.Problem = checkProblem(p, sync)
	}
	grants, err := n.reviewGrants(ctx, ReviewGrantsArgs{Contact: c.IdentityKey})
	out.ReviewGrants = grants.Grants
	return out, err
}

// awaitCheck reads the conversation with c until the session asked for
// ended, none could be asked for, or the budget ran out.
func (n *Node) awaitCheck(ctx context.Context, c protocol.PairingContactView, p pendingSync) (Conversation, protocol.ContactSyncView, error) {
	deadline := time.Now().Add(checkBudget)
	for {
		conv, sync, err := n.conversation(ctx, c, inboxSelection{limit: 1})
		if err != nil {
			return conv, sync, err
		}
		done, _ := p.outcome(sync)
		if done || p.refused != "" || !time.Now().Before(deadline) {
			return conv, sync, nil
		}
		if err := sleep(ctx, syncPoll); err != nil {
			return conv, sync, err
		}
	}
}

// checkProblem is why a check didn't reach the machine.
func checkProblem(p pendingSync, s protocol.ContactSyncView) string {
	switch {
	case p.refused != "":
		return p.refused
	case s.Failures > p.failures && s.LastFailure != "":
		return s.LastFailure
	case !s.Dials:
		return "it dials this Mac, so a check here waits for its next session; none came in " + checkBudget.String()
	}
	return "no session with it finished within " + checkBudget.String()
}

const checkConnectionDescription = "Only at the Mac owner's request: check one paired machine now. Asks it for a session, " +
	"waits up to " + "10s" + " for it, and answers whether it was reached (or why not), its last success, the agents it shares " +
	"and this Mac shares with it, and the review permissions this Mac grants it. Changes nothing."

func addCheckConnectionTool(s *mcp.Server, n *Node) {
	readOnly := true
	mcp.AddTool(s, &mcp.Tool{Name: "check_connection", Description: checkConnectionDescription, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: readOnly}},
		func(ctx context.Context, _ *mcp.CallToolRequest, args CheckConnectionArgs) (*mcp.CallToolResult, CheckConnectionResult, error) {
			out, err := n.checkConnection(ctx, args)
			return nil, out, err
		})
}
