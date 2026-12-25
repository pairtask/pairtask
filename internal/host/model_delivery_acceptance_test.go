package host

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

func TestModelDeliveryCodexTurnKeepsVerdictWithoutSeals(t *testing.T) {
	p, up, down := proxyFixture(t)
	startThread(t, p)
	frameAt(t, up)
	frameAt(t, down)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	msg := protocol.Message{
		Type: protocol.TypeMsg, Origin: protocol.OriginRemote, From: "peer",
		MessageID: "review", Seal: "relay-seal-fixture",
		Remote: &protocol.Remote{Label: "desktop", Origin: "origin-seal-fixture"},
		Verification: &protocol.Verification{
			State:  signing.Verified,
			Signer: &signing.Signer{Kind: "agent", ID: "peer", Basis: signing.BasisWorkspace},
		},
		Payload: json.RawMessage(`{"text":"review complete"}`),
	}
	done := make(chan error, 1)
	go func() { done <- p.Publish(ctx, msg) }()
	request := frameAt(t, up)
	if request.Method != "turn/start" {
		t.Fatalf("wrong method: %s", request.Method)
	}
	var params struct {
		ToolOutput struct{ Output string } `json:"toolOutput"`
	}
	check(t, json.Unmarshal(request.Params, &params))
	var fields map[string]json.RawMessage
	check(t, json.Unmarshal([]byte(params.ToolOutput.Output), &fields))
	var remote map[string]json.RawMessage
	check(t, json.Unmarshal(fields["remote"], &remote))
	check(t, p.FromHost(ctx, Frame{ID: request.ID, Result: json.RawMessage(`{"turn":{"id":"review-turn"}}`)}))
	check(t, <-done)
	if _, ok := fields["seal"]; ok {
		t.Error("Codex turn includes the relay seal")
	}
	if _, ok := remote["origin"]; ok {
		t.Error("Codex turn includes the original author's seal")
	}
	var delivered protocol.Message
	check(t, json.Unmarshal([]byte(params.ToolOutput.Output), &delivered))
	if delivered.MessageID != msg.MessageID || delivered.Origin != msg.Origin ||
		delivered.Remote.Label != msg.Remote.Label || string(delivered.Payload) != string(msg.Payload) {
		t.Fatal("Codex turn changed message provenance or payload")
	}
	if delivered.Verification == nil || delivered.Verification.State != signing.Verified ||
		delivered.Verification.Signer == nil || *delivered.Verification.Signer != *msg.Verification.Signer {
		t.Fatal("Codex turn lost the adapter's verification verdict")
	}
	if msg.Remote.Origin != "origin-seal-fixture" {
		t.Fatal("publishing mutated the adapter's remote proof")
	}
}
