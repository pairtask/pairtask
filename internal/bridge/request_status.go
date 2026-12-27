package bridge

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/protocol"
)

type requestStatusClient interface {
	RequestStatus(context.Context, string) (*protocol.PairedRequestStatus, error)
}

type requestStatusResult struct {
	Request *protocol.PairedRequestStatus `json:"request"`
}

func addRequestStatusTool(s *mcp.Server, client messagingClient) {
	c, ok := client.(requestStatusClient)
	if !ok {
		return
	}
	tool := &mcp.Tool{
		Name: "request_status",
		Description: "Check one message you sent to a paired workspace by its original message_id, and always before you send the same thing again. " +
			"summary says in one sentence where it stands: waiting here, arrived, acknowledged, being worked on, answered or refused. " +
			"delivery is the peer broker's state: delivered means the other machine has it, not that an agent saw it. acknowledged_by are the agents there that saw it, which is no agreement. " +
			"claims are the tasks they took on it and review is where a review request stands, both as that workspace reports them. reply_id identifies a correlated answer. " +
			"A missing field means unknown: an older workspace reports less. A send refused here is found under its ID for a day. A null request means no retained outbound message belongs to you under that ID.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		MessageID string `json:"message_id"`
	}) (*mcp.CallToolResult, requestStatusResult, error) {
		request, err := c.RequestStatus(ctx, args.MessageID)
		return nil, requestStatusResult{Request: request}, err
	})
}

func (c *LazyClient) RequestStatus(ctx context.Context, id string) (*protocol.PairedRequestStatus, error) {
	client, err := c.connection(ctx)
	if err != nil {
		return nil, err
	}
	return client.RequestStatus(ctx, id)
}

func (c *Client) RequestStatus(ctx context.Context, id string) (*protocol.PairedRequestStatus, error) {
	if c.protocolVersion < protocol.RequestStatusVersion {
		return nil, fmt.Errorf("request_status requires broker protocol version %d", protocol.RequestStatusVersion)
	}
	if id == "" || len(id) > 128 {
		return nil, fmt.Errorf("message_id must be 1 to 128 bytes")
	}
	m := protocol.Message{Type: protocol.TypeRequestStatusGet, MessageID: id, RequestID: uuid.NewString()}
	reply, err := c.expect(m.RequestID)
	if err != nil {
		return nil, err
	}
	defer c.forget(m.RequestID)
	if err = c.writeFrame(ctx, m); err != nil {
		return nil, err
	}
	out, err := c.awaitStatus(ctx, reply)
	if err != nil {
		return nil, err
	}
	if out.Type != protocol.TypeRequestStatusResult {
		return nil, fmt.Errorf("request_status: %s %s", out.Code, out.Detail)
	}
	return out.RequestStatus, nil
}
