package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

const relaySeal = "relay-seal-fixture"
const originSeal = "origin-seal-fixture"

// The client has already attached its verdict. These markers represent
// proofs retained by the adapter, with no keys or broker needed by the tests.
func verifiedModelFrame() protocol.Message {
	return protocol.Message{
		Type: protocol.TypeMsg, MessageID: "answer", From: "operator",
		InReplyTo: "request", AckRequested: true, Durable: true,
		Origin: protocol.OriginRemote, Seal: relaySeal,
		Remote: &protocol.Remote{
			Contact: "paired-workspace", Label: "desktop", MessageID: "remote-answer", Origin: originSeal,
		},
		Verification: &protocol.Verification{
			State: signing.Verified, OperatorDelegate: true,
			Signer: &signing.Signer{
				Kind: "operator", ID: "operator", Basis: signing.BasisPerson,
				SamePerson: &signing.SamePerson{By: "accepted"},
			},
		},
		Payload: json.RawMessage(`{"text":"review complete"}`),
	}
}

func assertModelFrame(t *testing.T, data []byte, original protocol.Message) {
	t.Helper()
	var fields map[string]json.RawMessage
	requireNoError(t, json.Unmarshal(data, &fields))
	var remote map[string]json.RawMessage
	requireNoError(t, json.Unmarshal(fields["remote"], &remote))
	_, sealShown := fields["seal"]
	_, originShown := remote["origin"]
	if sealShown || originShown {
		t.Errorf("model output contains raw proof fields: seal=%t, remote.origin=%t", sealShown, originShown)
	}
	var delivered protocol.Message
	requireNoError(t, json.Unmarshal(data, &delivered))
	if delivered.Remote == nil {
		t.Fatal("model output lost the remote workspace")
	}
	delivered.Seal = ""
	delivered.Remote.Origin = ""

	assertEqual(t, "original relay seal", original.Seal, relaySeal)
	assertEqual(t, "original author's seal", original.Remote.Origin, originSeal)
	want := original
	want.Seal = ""
	remoteCopy := *original.Remote
	remoteCopy.Origin = ""
	want.Remote = &remoteCopy
	if !reflect.DeepEqual(delivered, want) {
		t.Fatal("model output changed message metadata, verdict or payload")
	}
}

func TestModelDeliveryClaudeChannelKeepsVerdictWithoutSeals(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	st, ct := mcp.NewInMemoryTransports()
	channel := &ChannelTransport{Transport: st}
	server, err := channel.Connect(ctx)
	requireNoError(t, err)
	defer server.Close()
	client, err := ct.Connect(ctx)
	requireNoError(t, err)
	defer client.Close()
	message := verifiedModelFrame()
	published := make(chan error, 1)
	go func() { published <- channel.Publish(ctx, message) }()
	frame, err := client.Read(ctx)
	requireNoError(t, err)
	requireNoError(t, <-published)
	notification, ok := frame.(*jsonrpc.Request)
	if !ok {
		t.Fatalf("notification has type %T", frame)
	}
	var params struct {
		Content string
		Meta    map[string]string
	}
	requireNoError(t, json.Unmarshal(notification.Params, &params))
	assertEqual(t, "workspace label", params.Meta["workspace"], message.Remote.Label)
	assertModelFrame(t, []byte(params.Content), message)
}

func TestModelDeliveryMessageToolsKeepVerdictWithoutSeals(t *testing.T) {
	for _, tool := range []string{"receive", "wait", "wait_reply"} {
		t.Run(tool, func(t *testing.T) {
			message := verifiedModelFrame()
			adapter, _ := pipeClient(t)
			requireNoError(t, adapter.bufferMessage(message))
			session := connectMCP(t, adapter)
			args := map[string]any{}
			if tool == "wait_reply" {
				args["message_id"] = message.InReplyTo
				args["from"] = message.From
			}
			result := call(t, session, tool, args)
			out := structuredResult[struct {
				modelInbox
				Reply   modelInbox `json:"inbox"`
				Outcome string     `json:"outcome"`
			}](t, result)
			if tool == "wait_reply" {
				assertEqual(t, "reply outcome", out.Outcome, "reply")
				out.modelInbox = out.Reply
			}
			assertModelToolFrame(t, result, out.modelInbox, message)
		})
	}
}

type modelInbox struct {
	Messages []json.RawMessage `json:"messages"`
}

func assertModelToolFrame(t *testing.T, result *mcp.CallToolResult, inbox modelInbox, message protocol.Message) {
	t.Helper()
	if len(inbox.Messages) != 1 {
		t.Fatalf("model received %d messages, want one", len(inbox.Messages))
	}
	assertModelFrame(t, inbox.Messages[0], message)
	content, err := json.Marshal(result.Content)
	requireNoError(t, err)
	if bytes.Contains(content, []byte(relaySeal)) || bytes.Contains(content, []byte(originSeal)) {
		t.Error("tool text content includes seals")
	}
}

func TestModelDeliveryDelegatedToolKeepsVerdictAndRawParentCopy(t *testing.T) {
	message := verifiedModelFrame()
	adapter, _ := pipeClient(t)
	requireNoError(t, adapter.bufferMessage(message))
	delegation, err := newListenerDelegation(adapter, time.Minute)
	requireNoError(t, err)
	t.Cleanup(delegation.Close)

	session := connectMCP(t, adapter)
	result := call(t, session, "wait_delegated", delegatedArgs(delegation.grant, 0))
	out := structuredResult[struct {
		Inbox      modelInbox `json:"inbox"`
		NextCursor uint64     `json:"next_cursor"`
	}](t, result)
	assertModelToolFrame(t, result, out.Inbox, message)
	if out.NextCursor == 0 {
		t.Fatal("the model response lost its delegation cursor")
	}
	parent, err := adapter.Receive(context.Background(), 1, 0)
	requireNoError(t, err)
	if len(parent.Messages) != 1 || !reflect.DeepEqual(parent.Messages[0], message) {
		t.Fatal("the delegated tool modified or consumed the parent's frame")
	}
}
