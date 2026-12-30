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
	Contact   string    `json:"contact"`
	Name      string    `json:"name,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
	Reached   bool      `json:"reached"`
	Live      bool      `json:"live,omitempty"`
	Problem   string    `json:"problem,omitempty"`
	// Waiting: not reached, but not known to be down either. It opens the
	// sessions, and opened none during the check.
	Waiting      bool                       `json:"waiting,omitempty"`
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
	if p.refused == "" { // asked for none, so a session since isn't its answer
		_, out.Reached = p.outcome(sync)
	}
	out.Live, out.LastSuccess = sync.Live, sync.LastSuccess
	out.Directory, out.Shared = conv.Directory, conv.Shared
	if !out.Reached {
		out.Problem, out.Waiting = checkProblem(p, sync)
	}
	grants, err := n.reviewGrants(ctx, ReviewGrantsArgs{Contact: c.IdentityKey})
	out.ReviewGrants = grants.Grants
	return out, err
}

// awaitCheck reads the conversation with c until the session asked for
// ended, none could be asked for, or the budget ran out.
func (n *Node) awaitCheck(ctx context.Context, c protocol.PairingContactView, p pendingSync) (Conversation, protocol.ContactSyncView, error) {
	r := inboxRead{n: n, deadline: time.Now().Add(checkBudget)}
	for {
		conv, sync, err := n.conversation(ctx, c, inboxSelection{limit: 1})
		if err != nil {
			return conv, sync, err
		}
		if done, _ := p.outcome(sync); r.settled(done, p) {
			return conv, sync, nil
		}
		if err := sleep(ctx, syncPoll); err != nil {
			return conv, sync, err
		}
	}
}

// checkProblem is why a check didn't reach the machine, and whether it
// only waits for it: this side can't open a session to find out.
func checkProblem(p pendingSync, s protocol.ContactSyncView) (problem string, waiting bool) {
	switch {
	case p.refused != "":
		return p.refused, false
	case s.Failures > p.failures && s.LastFailure != "":
		return s.FailureWords(), false
	case !s.Dials:
		return "it opens the connection to this Mac, and hasn't yet", true
	}
	return "no answer within " + checkBudget.String(), false
}

const checkConnectionDescription = "Only at the Mac owner's request: check one paired machine now. Asks it for a session, " +
	"waits up to 10 seconds for it, and answers whether it was reached (or why not), its last success, the agents it shares " +
	"and this Mac shares with it, and the review permissions this Mac grants it. Changes nothing."

func addCheckConnectionTool(s *mcp.Server, n *Node) {
	readOnly := true
	mcp.AddTool(s, &mcp.Tool{Name: "check_connection", Description: checkConnectionDescription, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: readOnly}},
		func(ctx context.Context, _ *mcp.CallToolRequest, args CheckConnectionArgs) (*mcp.CallToolResult, CheckConnectionResult, error) {
			out, err := n.checkConnection(ctx, args)
			return nil, out, err
		})
}
