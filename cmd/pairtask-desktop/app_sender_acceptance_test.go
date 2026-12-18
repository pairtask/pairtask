//go:build linux

package main

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

// Use the same Desktop broker for the chat and the extension. The other
// workspace trusts this person's tasks, so a mistaken use of the person's
// key for a tool send would grant the app real authority.
func TestDesktopAppAndPersonHaveDistinctSigners(t *testing.T) {
	f := newDesktopMCPFixture(t)
	f.redeem(t)
	worker := f.b.connectAgent(t, "b-worker")
	f.b.shareAgents(t, f.identity, "b-worker")
	seal := f.chatSigner(t)
	sendPerson := func(text string) protocol.Message {
		t.Helper()
		req := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpSend, ContactKey: f.bIdentity, ContactTo: []string{"b-worker"}, MessageID: uuid.NewString(), ContactText: text}
		req.Seal = seal(req)
		if result := f.a.Call(t.Context(), req); result.Type != protocol.TypeOperatorContactResult {
			t.Fatalf("chat: %s %s", result.Code, result.Detail)
		}
		return awaitAgentMessage(t, worker, text)
	}
	sendPerson("introduce chat identity")
	trustDesktopPerson(t, f)
	person := sendPerson("personal task")
	checkDesktopSigner(t, person, desktopSigner{f.identity, signing.SenderOperator, signing.BasisPerson})
	if person.From != protocol.OperatorID || !person.Verification.OperatorDelegate {
		t.Fatal("the trusted person's task lost its grant")
	}
	f.shareApp(t, f.bIdentity)
	sent := f.sendToAgent(t, "b-worker", "message from the app")
	app := awaitAgentMessage(t, worker, "message from the app")
	checkDesktopApp(t, app, sent.From, f.identity)
}

func checkDesktopApp(t *testing.T, app protocol.Message, sentBy, workspace string) {
	t.Helper()
	checkDesktopSigner(t, app, desktopSigner{workspace, signing.SenderAgent, signing.BasisWorkspace})
	if app.Verification.OperatorDelegate || app.Verification.Signer.SamePerson != nil {
		t.Fatal("app inherited the person's authority")
	}
	if app.From != "claude-desktop" || app.From != app.Verification.Signer.ID {
		t.Fatalf("app display and signer disagree: %q %+v", app.From, app.Verification.Signer)
	}
	if sentBy != app.From {
		t.Fatalf("sender saw %q, receiver saw %q", sentBy, app.From)
	}
}

type desktopSigner struct {
	workspace, kind string
	basis           signing.Basis
}

func checkDesktopSigner(t *testing.T, msg protocol.Message, want desktopSigner) {
	t.Helper()
	v := msg.Verification
	if msg.Seal == "" || v == nil {
		t.Fatalf("missing seal or verification for %s", want.kind)
	}
	if v.State != signing.Verified || v.Signer == nil {
		t.Fatalf("unverified %s: %+v", want.kind, v)
	}
	s := v.Signer
	if got := (desktopSigner{s.Workspace, s.Kind, s.Basis}); got != want {
		t.Fatalf("signer %+v, want %+v", got, want)
	}
}

func trustDesktopPerson(t *testing.T, f *desktopMCPFixture) {
	t.Helper()
	req := protocol.Message{Type: protocol.TypeOperatorContact, ProtocolVersion: protocol.Version, ContactKey: f.identity, ContactOp: protocol.ContactOpPersonKeys}
	out := f.b.call(t, req)
	if out.ContactPage == nil || out.ContactPage.PersonKeys == nil {
		t.Fatal("no person keys")
	}
	keys := out.ContactPage.PersonKeys
	if len(keys.Keys) != 1 {
		t.Fatalf("expected one person key, got %d", len(keys.Keys))
	}
	req.ContactEpoch, req.ContactText = keys.Pairing, keys.Keys[0].KeyID
	for _, op := range []string{protocol.ContactOpPinPerson, protocol.ContactOpMarkSelf, protocol.ContactOpAllowTasks} {
		req.ContactOp = op
		f.b.call(t, req)
	}
	// A task must be signed strictly after the grant at millisecond resolution.
	time.Sleep(2 * time.Millisecond)
}
