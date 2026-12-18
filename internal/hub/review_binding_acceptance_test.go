package hub

import (
	"slices"
	"testing"
	"time"

	"github.com/pairtask/pairtask/internal/chatcmd"
	"github.com/pairtask/pairtask/internal/peer/messaging"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/signing"
)

func TestReviewSealBindsMetadata(t *testing.T) {
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpReviewAsk, ContactKey: "peer", ContactTo: []string{"reviewer"}, MessageID: "review-signature", ContactText: "review my changes",
		ReviewAsk: &protocol.ReviewAsk{ReviewTarget: protocol.ReviewTarget{Forge: "github", Repository: "pairtask/pairtask", Change: "295"}, Base: "base", Head: "head", Scope: "review scope"}}
	seal := signing.Seal{Header: chatcmd.SealHeader(msg, "local", time.Now())}
	if !contactSealSigns(seal, msg) {
		t.Fatal("original request did not match")
	}
	for field, change := range map[string]func(*protocol.ReviewAsk){
		"head":    func(a *protocol.ReviewAsk) { a.Head = "other" },
		"base":    func(a *protocol.ReviewAsk) { a.Base = "other" },
		"forge":   func(a *protocol.ReviewAsk) { a.Forge = "other" },
		"change":  func(a *protocol.ReviewAsk) { a.Change = "other" },
		"target":  func(a *protocol.ReviewAsk) { a.Repository = "other/project" },
		"scope":   func(a *protocol.ReviewAsk) { a.Scope = "other" },
		"publish": func(a *protocol.ReviewAsk) { a.Publish = true },
		"formal":  func(a *protocol.ReviewAsk) { a.Formal = true },
	} {
		altered := *msg.ReviewAsk
		change(&altered)
		copy := msg
		copy.ReviewAsk = &altered
		if contactSealSigns(seal, copy) {
			t.Errorf("original header still matches changed %s", field)
		}
	}
}

// Independent SHA-512 vector for the UTF-8 byte lengths and raw flag 0x03.
func TestReviewBindingOperatorAndAgentAgree(t *testing.T) {
	const want = "review-sha512:fde0f1a8dedec5ecbbc2e5ff4b9ff0400c65586689d94ab6d577fbc8ee3f14b2f1e0d8142ed02549745607adea101a4b510f8145ff4226db9b540f5626113013"
	h, contact := remoteHubFixture(t)
	seal := h.peerSealer(t.Context())
	if seal == nil {
		t.Fatal("no broker signer")
	}
	ask := &protocol.ReviewAsk{ReviewTarget: protocol.ReviewTarget{Forge: "github", Repository: "pairtask/pairtask", Change: "293"}, Base: "base", Head: "head", Scope: "audit π", Publish: true, Formal: true, Supersedes: "local-only"}
	msg := protocol.Message{Type: protocol.TypeOperatorContact, ContactOp: protocol.ContactOpReviewAsk, ContactKey: contact, ContactTo: []string{"reviewer"}, MessageID: "review-vector", ReviewAsk: ask}
	now := time.Now()
	header := chatcmd.SealHeader(msg, h.identity.Fingerprint(), now)
	if !slices.Contains(header.Recipients, want) {
		t.Fatalf("operator recipients %v", header.Recipients)
	}
	raw := seal(contact, messaging.Message{ID: msg.MessageID, From: "author", To: msg.ContactTo, Text: protocol.ContactSealText(msg), Review: wireAsk(ask), CreatedAt: now})
	broker, err := signing.ParseSeal(raw)
	messageWorkerOK(t, err)
	if !slices.Equal(header.Recipients, broker.Header.Recipients) {
		t.Fatalf("agent recipients %v, operator %v", broker.Header.Recipients, header.Recipients)
	}
}
