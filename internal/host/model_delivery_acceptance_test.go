package host

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

func TestModelDeliveryCodexTurnKeepsVerdictWithoutSeals(t *testing.T) {
	original := codexDeliveryMessage("relay-seal-fixture", "origin-seal-fixture")
	payload := publishCodexDelivery(t, original)
	assertCodexDeliveryOmitsSeals(t, payload)

	var delivered protocol.Message
	check(t, json.Unmarshal(payload, &delivered))
	delivered.Seal = ""
	if delivered.Remote != nil {
		delivered.Remote.Origin = ""
	}
	if expected := codexDeliveryMessage("", ""); !reflect.DeepEqual(delivered, expected) {
		t.Error("Codex turn changed the verification, provenance or payload")
	}
	if expected := codexDeliveryMessage("relay-seal-fixture", "origin-seal-fixture"); !reflect.DeepEqual(original, expected) {
		t.Error("publishing mutated the adapter's frame")
	}
}

func codexDeliveryMessage(seal, authorSeal string) protocol.Message {
	return protocol.Message{
		Type: protocol.TypeMsg, Origin: protocol.OriginRemote, From: "peer",
		MessageID: "review", Seal: seal,
		Remote: &protocol.Remote{Label: "desktop", Origin: authorSeal},
		Verification: &protocol.Verification{
			State:  signing.Verified,
			Signer: &signing.Signer{Kind: "agent", ID: "peer", Basis: signing.BasisWorkspace},
		},
		Payload: json.RawMessage(`{"text":"review complete"}`),
	}
}

func publishCodexDelivery(t *testing.T, msg protocol.Message) []byte {
	t.Helper()
	p, up, down := proxyFixture(t)
	startThread(t, p)
	frameAt(t, up)
	frameAt(t, down)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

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
	check(t, p.FromHost(ctx, Frame{ID: request.ID, Result: json.RawMessage(`{"turn":{"id":"review-turn"}}`)}))
	check(t, <-done)
	return []byte(params.ToolOutput.Output)
}

func assertCodexDeliveryOmitsSeals(t *testing.T, payload []byte) {
	t.Helper()
	var proofFields struct {
		Seal   json.RawMessage `json:"seal"`
		Remote struct {
			Origin json.RawMessage `json:"origin"`
		} `json:"remote"`
	}
	check(t, json.Unmarshal(payload, &proofFields))
	if proofFields.Seal != nil {
		t.Error("Codex turn includes the relay seal")
	}
	if proofFields.Remote.Origin != nil {
		t.Error("Codex turn includes the original author's seal")
	}
}
