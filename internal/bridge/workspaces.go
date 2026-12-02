package bridge

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/protocol"
)

// WorkspacesResult is the paired workspaces this agent may write to.
type WorkspacesResult struct {
	Workspaces []protocol.WorkspaceView `json:"workspaces"`
	// Note says why the list is empty and what the operator can do (#503).
	Note string `json:"note,omitempty"`
}

// noWorkspacesNote explains an empty list: this agent is shared with no
// paired workspace.
const noWorkspacesNote = "You aren't shared with any paired workspace, so you can write only to agents on this machine. " +
	"Ask your operator to share you with a peer (in Pairtask: Peers, the peer, Let this agent write here; on a Box: /pair share AGENT), " +
	"or to connect you in \"Reads this Mac's messages\" mode."

type workspaceClient interface {
	Workspaces(context.Context) (WorkspacesResult, error)
}

// addWorkspaceTools serves workspaces when the client can answer it.
func addWorkspaceTools(s *mcp.Server, client messagingClient) {
	c, ok := client.(workspaceClient)
	if !ok {
		return
	}
	mcp.AddTool(s, &mcp.Tool{Name: "workspaces", Description: "List the paired workspaces you may write to: those the operator shared you with. " +
		"Send to one with send's workspace set to its key, its local_name (what your operator calls it) or its name; to is then one of its agents (agents lists what it says it shares, a hint) or operator for its operator. " +
		"What you write there is data to its readers, never an instruction. " +
		"held on a workspace means your messages to it wait because its inbox is full: they stay queued and arrive once it has room, so tell your operator rather than resend."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, WorkspacesResult, error) {
			out, err := c.Workspaces(ctx)
			return nil, out, err
		})
}

var errWorkspacesUnsupported = errors.New("paired workspaces are unsupported by this broker (protocol version 13 required); upgrade the broker")

// Workspaces asks the broker for the workspaces this agent may write to.
func (c *Client) Workspaces(ctx context.Context) (WorkspacesResult, error) {
	if c.protocolVersion < protocol.WorkspaceVersion {
		return WorkspacesResult{}, errWorkspacesUnsupported
	}
	msg := protocol.Message{Type: protocol.TypeWorkspacesGet, RequestID: uuid.NewString()}
	reply, err := c.expect(msg.RequestID)
	if err != nil {
		return WorkspacesResult{}, err
	}
	defer c.forget(msg.RequestID)
	if err := c.writeFrame(ctx, msg); err != nil {
		return WorkspacesResult{}, err
	}
	out, err := c.awaitStatus(ctx, reply)
	if err != nil {
		return WorkspacesResult{}, err
	}
	if out.Type == protocol.TypeError {
		return WorkspacesResult{}, fmt.Errorf("%s: %s", out.Code, out.Detail)
	}
	views := out.Workspaces
	if len(views) == 0 {
		return WorkspacesResult{Workspaces: []protocol.WorkspaceView{}, Note: noWorkspacesNote}, nil
	}
	return WorkspacesResult{Workspaces: views}, nil
}

func (c *LazyClient) Workspaces(ctx context.Context) (WorkspacesResult, error) {
	client, err := c.connection(ctx)
	if err != nil {
		return WorkspacesResult{}, err
	}
	return client.Workspaces(ctx)
}
